// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package actions

import (
	"context"
	"errors"
	"strings"
	"testing"

	actions_model "gitea.dev/models/actions"
	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	issues_model "gitea.dev/models/issues"
	pull_model "gitea.dev/models/pull"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	actions_module "gitea.dev/modules/actions"
	"gitea.dev/modules/actions/jobparser"
	"gitea.dev/modules/commitstatus"
	"gitea.dev/modules/git"
	api "gitea.dev/modules/structs"
	"gitea.dev/modules/test"
	webhook_module "gitea.dev/modules/webhook"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIfNeedApproval(t *testing.T) {
	alwaysWrite := func(_ context.Context, _ *repo_model.Repository, _ *user_model.User) (bool, error) {
		return true, nil
	}
	neverWrite := func(_ context.Context, _ *repo_model.Repository, _ *user_model.User) (bool, error) {
		return false, nil
	}
	hasMerged := func(_ context.Context, _, _ int64) (bool, error) { return true, nil }
	noMerged := func(_ context.Context, _, _ int64) (bool, error) { return false, nil }
	errPerm := errors.New("perm error")
	errMerge := errors.New("merge error")

	forkRun := &actions_model.ActionRun{IsForkPullRequest: true, TriggerEvent: actions_module.GithubEventPullRequest}
	nonForkRun := &actions_model.ActionRun{IsForkPullRequest: false, TriggerEvent: actions_module.GithubEventPullRequest}
	prTargetRun := &actions_model.ActionRun{IsForkPullRequest: true, TriggerEvent: actions_module.GithubEventPullRequestTarget}

	repo := &repo_model.Repository{ID: 1}
	normalUser := &user_model.User{ID: 10}
	restrictedUser := &user_model.User{ID: 11, IsRestricted: true}

	for _, tt := range []struct {
		name      string
		run       *actions_model.ActionRun
		user      *user_model.User
		canWrite  func(context.Context, *repo_model.Repository, *user_model.User) (bool, error)
		hasMerged func(context.Context, int64, int64) (bool, error)
		check     assert.BoolAssertionFunc
	}{
		{"not a fork PR never needs approval", nonForkRun, normalUser, alwaysWrite, hasMerged, assert.False},
		{"pull_request_target never needs approval even when fork", prTargetRun, normalUser, alwaysWrite, hasMerged, assert.False},
		{"restricted user always needs approval", forkRun, restrictedUser, alwaysWrite, hasMerged, assert.True},
		{"fork PR with write permission does not need approval", forkRun, normalUser, alwaysWrite, noMerged, assert.False},
		{"fork PR with merged PR but no write permission does not need approval", forkRun, normalUser, neverWrite, hasMerged, assert.False},
		{"fork PR with no write and no merged PR needs approval", forkRun, normalUser, neverWrite, noMerged, assert.True},
		{"fork PR by the ghost user is not trusted by its merged PRs", forkRun, user_model.NewGhostUser(), neverWrite, hasMerged, assert.True},
		{"fork PR by the actions user is not trusted by its merged PRs", forkRun, user_model.NewActionsUser(), neverWrite, hasMerged, assert.True},
	} {
		t.Run(tt.name, func(t *testing.T) {
			need, err := ifNeedApprovalWith(t.Context(), tt.run, repo, tt.user, tt.canWrite, tt.hasMerged)
			require.NoError(t, err)
			tt.check(t, need)
		})
	}

	t.Run("canWriteActions error is propagated", func(t *testing.T) {
		failWrite := func(_ context.Context, _ *repo_model.Repository, _ *user_model.User) (bool, error) {
			return false, errPerm
		}
		_, err := ifNeedApprovalWith(t.Context(), forkRun, repo, normalUser, failWrite, noMerged)
		require.ErrorIs(t, err, errPerm)
	})

	t.Run("hasMergedPR error is propagated", func(t *testing.T) {
		failMerge := func(_ context.Context, _, _ int64) (bool, error) { return false, errMerge }
		_, err := ifNeedApprovalWith(t.Context(), forkRun, repo, normalUser, neverWrite, failMerge)
		require.ErrorIs(t, err, errMerge)
	})

	t.Run("restricted user skips permission check entirely", func(t *testing.T) {
		// The perm and merge functions must not be called for a restricted user.
		called := false
		trackWrite := func(_ context.Context, _ *repo_model.Repository, _ *user_model.User) (bool, error) {
			called = true
			return true, nil
		}
		need, err := ifNeedApprovalWith(t.Context(), forkRun, repo, restrictedUser, trackWrite, noMerged)
		require.NoError(t, err)
		assert.True(t, need)
		assert.False(t, called, "permission check must not run for restricted user")
	})
}

func TestWorkflowMatchPayloadUsesStackTrunkWithoutChangingEvent(t *testing.T) {
	payload := &api.PullRequestPayload{PullRequest: &api.PullRequest{
		Base:  &api.PRBranchInfo{Ref: "feature-parent", Sha: "parent-sha"},
		Stack: &api.PullRequestStackRef{Base: &api.PullRequestStackBase{Ref: "release", Sha: "trunk-sha"}},
	}}

	matched, ok := workflowMatchPayload(payload).(*api.PullRequestPayload)
	require.True(t, ok)
	assert.Equal(t, "release", matched.PullRequest.Base.Ref)
	assert.Equal(t, "trunk-sha", matched.PullRequest.Base.Sha)
	assert.Equal(t, "feature-parent", payload.PullRequest.Base.Ref)
	assert.Equal(t, "parent-sha", payload.PullRequest.Base.Sha)
}

func TestNestedStackWorkflowContext(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1})
	addStack := func(pullID int64, head, trunk string) *issues_model.PullRequestStack {
		stack := &issues_model.PullRequestStack{RepoID: repo.ID, TrunkBranch: trunk, State: issues_model.StackStateOpen}
		require.NoError(t, db.Insert(ctx, stack))
		require.NoError(t, db.Insert(ctx, &issues_model.StackBranchClaim{StackID: stack.ID, PullRequestID: pullID, BranchKey: issues_model.StackBranchKey(repo.ID, head)}))
		require.NoError(t, db.Insert(ctx, &issues_model.StackEntry{StackID: stack.ID, PullRequestID: pullID, Position: 1}))
		return stack
	}
	lower := addStack(2, "branch2", "develop")
	addStack(5, "pr-to-update", "branch2")
	top := &issues_model.PullRequest{HeadRepoID: repo.ID, BaseRepoID: repo.ID, HeadBranch: "top", BaseBranch: "previous"}
	require.NoError(t, db.Insert(ctx, top))
	upper := addStack(top.ID, top.HeadBranch, "pr-to-update")
	payload := &api.PullRequestPayload{PullRequest: &api.PullRequest{
		Base: &api.PRBranchInfo{Ref: "previous", Sha: "previous-sha"},
		Head: &api.PRBranchInfo{Ref: "top", Sha: "top-sha"},
		Stack: &api.PullRequestStackRef{Number: upper.ID, Base: &api.PullRequestStackBase{
			Ref: upper.TrunkBranch, Sha: "trunk-sha", Repository: &api.Repository{ID: repo.ID},
		}},
	}}
	input := newNotifyInput(repo, &user_model.User{Name: "user"}, webhook_module.HookEventPullRequestSync).
		WithPullRequest(top).WithPayload(payload)
	require.NoError(t, input.prepareStackWorkflow(ctx))
	encoded, err := input.EncodedPayload()
	require.NoError(t, err)
	run := &actions_model.ActionRun{
		Repo: repo, RepoID: repo.ID, TriggerUser: input.Doer, Event: input.Event,
		EventPayload: encoded, TriggerEvent: actions_module.GithubEventPullRequestTarget,
		WorkflowRef: "refs/heads/main", WorkflowCommitSHA: "trusted-sha",
	}
	_, err = db.GetEngine(ctx).ID(lower.ID).Cols("trunk_branch").Update(&issues_model.PullRequestStack{TrunkBranch: "pr-to-update"})
	require.NoError(t, err)
	root, err := issues_model.ResolveStackRootBranch(ctx, upper)
	require.NoError(t, err)
	assert.Equal(t, upper.TrunkBranch, root, "a cycle must not select an arbitrary ancestor")
	_, err = db.GetEngine(ctx).ID(lower.ID).Cols("state").Update(&issues_model.PullRequestStack{State: issues_model.StackStateComplete})
	require.NoError(t, err)
	root, err = issues_model.ResolveStackRootBranch(ctx, upper)
	require.NoError(t, err)
	assert.Equal(t, "branch2", root)

	gitCtx := GenerateGiteaContext(ctx, run, nil, nil)
	assert.Equal(t, "develop", gitCtx["base_ref"])
	assert.Equal(t, "refs/heads/main", gitCtx["ref"])
	assert.Equal(t, "trusted-sha", gitCtx["sha"])
	assert.NotContains(t, gitCtx["event"], "stack_root_ref")
	base, _, _, _ := runRefs(run)
	assert.Equal(t, upper.TrunkBranch, base)
	event, err := run.GetPullRequestEventPayload()
	require.NoError(t, err)
	assert.Equal(t, "previous", event.PullRequest.Base.Ref)
	assert.Equal(t, "previous-sha", event.PullRequest.Base.Sha)
	assert.Equal(t, upper.TrunkBranch, event.PullRequest.Stack.Base.Ref)
	matched, ok := workflowMatchPayload(event).(*api.PullRequestPayload)
	require.True(t, ok)
	assert.Equal(t, upper.TrunkBranch, matched.PullRequest.Base.Ref)
}

func TestValidateStackWorkflowPayloadFailsClosed(t *testing.T) {
	stack := &issues_model.PullRequestStack{RepoID: 1, TrunkBranch: "release"}
	payload := &api.PullRequestPayload{PullRequest: &api.PullRequest{Stack: &api.PullRequestStackRef{Base: &api.PullRequestStackBase{Ref: "release", Sha: "trunk-sha"}}}}
	assert.Error(t, validateStackWorkflowPayload(stack, payload))
	payload.PullRequest.Stack.Base.Repository = &api.Repository{ID: 2}
	assert.Error(t, validateStackWorkflowPayload(stack, payload))
	payload.PullRequest.Stack.Base.Repository.ID = stack.RepoID
	assert.NoError(t, validateStackWorkflowPayload(stack, payload))
	payload.PullRequest.Stack.Base.Sha = ""
	assert.Error(t, validateStackWorkflowPayload(stack, payload))
	payload.PullRequest.Stack.Base.Sha = "trunk-sha"
	payload.PullRequest.Stack.Base.Ref = "feature-parent"
	assert.Error(t, validateStackWorkflowPayload(stack, payload))
	payload.PullRequest.Stack = nil
	assert.Error(t, validateStackWorkflowPayload(stack, payload))
	assert.Error(t, validateStackWorkflowPayload(stack, &api.PullRequestPayload{}))
	assert.Error(t, validateStackWorkflowPayload(stack, nil))
	assert.Error(t, validateStackWorkflowPayload(stack, &api.IssuePayload{}))
}

func TestValidateStackWorkflowPayloadAllowsComments(t *testing.T) {
	stack := &issues_model.PullRequestStack{RepoID: 1, TrunkBranch: "release"}
	payload := &api.IssueCommentPayload{
		Action:  api.HookIssueCommentCreated,
		Issue:   &api.Issue{Index: 1},
		Comment: &api.Comment{Body: "/apply"},
		IsPull:  true,
	}
	assert.NoError(t, validateStackWorkflowPayload(stack, payload))
	assert.Equal(t, payload, workflowMatchPayload(payload), "comment payloads must not be rewritten to the stack trunk")
}

func TestGetApprovalUsersAddsForkPullRequestAuthorUnlessDefaultBranchWorkflow(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	pr := unittest.AssertExistsAndLoadBean(t, &issues_model.PullRequest{ID: 1})
	doer := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})

	approvalUsers, err := getApprovalUsers(t.Context(), &notifyInput{Doer: doer, PullRequest: pr, Event: webhook_module.HookEventPullRequest}, true)
	require.NoError(t, err)
	require.Len(t, approvalUsers, 2)
	assert.Equal(t, []int64{doer.ID, pr.Issue.PosterID}, []int64{approvalUsers[0].ID, approvalUsers[1].ID})

	approvalUsers, err = getApprovalUsers(t.Context(), &notifyInput{Doer: doer, PullRequest: pr, Event: webhook_module.HookEventIssueComment}, true)
	require.NoError(t, err)
	assert.Equal(t, []*user_model.User{doer}, approvalUsers)

	pr.Issue.OriginalAuthor, pr.Issue.PosterID, pr.Issue.Poster = "someone", doer.ID, doer
	approvalUsers, err = getApprovalUsers(t.Context(), &notifyInput{Doer: doer, PullRequest: pr, Event: webhook_module.HookEventPullRequest}, true)
	require.NoError(t, err)
	assert.Equal(t, []*user_model.User{doer, user_model.NewGhostUser()}, approvalUsers)
}

func TestFilteredWorkflowCommitStatusForForkPullRequest(t *testing.T) {
	forkPR := &issues_model.PullRequest{
		Flow:       issues_model.PullRequestFlowGithub,
		BaseRepoID: 1,
		HeadRepoID: 2,
		Index:      1,
	}
	input := newNotifyInput(&repo_model.Repository{ID: 1}, &user_model.User{ID: 2}, actions_module.GithubEventPullRequest).WithPullRequest(forkPR)

	assert.True(t, isForkPullRequestInput(input))
	forkPR.BaseRepoID = forkPR.HeadRepoID
	assert.False(t, forkPR.IsFromFork())
	assert.True(t, isForkPullRequestInput(input), "a fork-owned upper PR still crosses the workflow destination")
	assert.Equal(t, "refs/pull/1/head", input.Ref.String())
	assert.False(t, shouldCreateSkippedCommitStatusForFilteredWorkflow(input, &actions_module.DetectedWorkflow{
		TriggerEvent: &jobparser.Event{Name: actions_module.GithubEventPullRequest},
	}))
	assert.True(t, shouldCreateSkippedCommitStatusForFilteredWorkflow(input, &actions_module.DetectedWorkflow{
		TriggerEvent: &jobparser.Event{Name: actions_module.GithubEventPullRequestTarget},
	}))

	assert.True(t, shouldCreateSkippedCommitStatusForFilteredWorkflow(newNotifyInput(&repo_model.Repository{ID: 1}, &user_model.User{ID: 2}, actions_module.GithubEventPullRequest), &actions_module.DetectedWorkflow{
		TriggerEvent: &jobparser.Event{Name: actions_module.GithubEventPullRequest},
	}))
}

func TestScopedWorkflowFiltersUseStackTrunk(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	source := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1})
	branch, err := git_model.GetBranchExisting(t.Context(), source.ID, source.DefaultBranch)
	require.NoError(t, err)
	payload := &api.PullRequestPayload{Action: api.HookIssueOpened, PullRequest: &api.PullRequest{
		Base:  &api.PRBranchInfo{Ref: "feature-parent", Sha: "parent-sha"},
		Stack: &api.PullRequestStackRef{Base: &api.PullRequestStackBase{Ref: "release", Sha: "trunk-sha"}},
	}}
	for _, tc := range []struct {
		filter  string
		matched bool
	}{
		{"branches: [release]", true},
		{"branches: [feature-parent]", false},
		{"branches-ignore: [release]", false},
		{"branches-ignore: [feature-parent]", true},
	} {
		t.Run(tc.filter, func(t *testing.T) {
			content := []byte("on:\n  pull_request:\n    " + tc.filter + "\njobs:\n  check:\n    runs-on: ubuntu-latest\n    steps:\n      - run: true\n")
			events, err := actions_module.GetEventsFromContent(content)
			require.NoError(t, err)
			workflow := &actions_module.ParsedScopedWorkflow{EntryName: "check.yml", Content: content, Events: events}
			size := workflow.MemorySize()
			defer test.MockVariableValue(&parsedScopedWorkflowCache, newScopedWorkflowCache(size))()
			parsedScopedWorkflowCache.add(source.ID, branch.CommitID, []*actions_module.ParsedScopedWorkflow{workflow}, size)
			matched, filtered, err := detectScopedWorkflowsForSource(t.Context(), &notifyInput{Repo: source, Event: actions_module.GithubEventPullRequest, Payload: payload}, nil, nil, nil, source, actions_module.NewPathFilter())
			require.NoError(t, err)
			assert.Equal(t, tc.matched, len(matched) == 1)
			assert.Equal(t, !tc.matched, len(filtered) == 1)
			assert.Equal(t, "feature-parent", payload.PullRequest.Base.Ref)
			assert.Equal(t, "parent-sha", payload.PullRequest.Base.Sha)
		})
	}
}

func TestDetectAndHandleSchedulesDropsRemovedWorkflows(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1})
	require.NoError(t, actions_model.ReplaceScheduleTasksByRepo(t.Context(), repo.ID, []*actions_model.ActionSchedule{{RepoID: repo.ID, WorkflowID: "removed.yml"}}))

	require.NoError(t, DetectAndHandleSchedules(t.Context(), repo))
	unittest.AssertNotExistsBean(t, &actions_model.ActionSchedule{RepoID: repo.ID})
}

func TestNotifySkipsLongRefName(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1})
	doer := repo.MustOwner(ctx)
	defer test.MockVariableValue(&EmitJobsIfReadyByRun, func(_runID int64) error { return nil })()

	const workflowRef = "refs/heads/long-ref-name"
	require.NoError(t, git.ForceFastImport(ctx, repo, []git.FastImportCommand{{
		Ref:   workflowRef,
		Files: []git.FastImportFile{{Path: ".gitea/workflows/create.yml", Content: "on: create\njobs: {check: {runs-on: linux, steps: [{run: echo}]}}\n"}},
	}}))
	defer func() { assert.NoError(t, git.RemoveRef(ctx, repo, workflowRef)) }()
	commitID, err := git.GetFullCommitID(ctx, repo, workflowRef)
	require.NoError(t, err)

	for _, length := range []int{245, 246} {
		new(actionsNotifier).CreateRef(ctx, doer, repo, git.RefNameFromTag(strings.Repeat("a", length)), commitID)
	}
	run := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionRun{RepoID: repo.ID, WorkflowID: "create.yml"})
	assert.Len(t, run.Ref, 255)
	unittest.AssertCount(t, &actions_model.ActionRun{RepoID: repo.ID, WorkflowID: "create.yml"}, 1)
}

func TestMergeQueueWorkflowEvents(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1})
	doer := repo.MustOwner(ctx)
	notifier := new(actionsNotifier)

	defer test.MockVariableValue(&EmitJobsIfReadyByRun, func(_runID int64) error { return nil })()
	require.NoError(t, db.Insert(ctx, &git_model.ProtectedBranch{
		RepoID: repo.ID, RuleName: repo.DefaultBranch,
		ProtectedBranchConfig: git_model.ProtectedBranchConfig{EnableStatusCheck: true, StatusCheckContexts: []string{"*"}},
	}))

	const groupRef = "refs/heads/gitea-merge-queue/master/pr-1"
	const touchingRef, laterRef = "refs/heads/gitea-merge-queue/master/pr-2", "refs/heads/gitea-merge-queue/master/pr-3"
	require.NoError(t, git.ForceFastImport(ctx, repo, []git.FastImportCommand{
		{
			Ref: groupRef,
			Files: []git.FastImportFile{{Path: ".gitea/workflows/queue.yml", Content: `
on: {push: {}, create: {}, merge_group: {types: [checks_requested, destroyed]}, pull_request: {types: [dequeued]}}
concurrency: {group: '${{ github.ref }}', cancel-in-progress: true}
jobs: {check: {runs-on: linux, steps: [{run: echo done}]}}
`}, {Path: ".gitea/workflows/deploy.yml", Content: `
on: {merge_group: {paths: ['deploy/**']}}
jobs: {e2e: {runs-on: linux, steps: [{run: echo done}]}}
`}, {Path: ".gitea/workflows/build.yml", Content: `
on: {merge_group: {paths-ignore: [README.md, '.gitea/**']}}
jobs: {test: {runs-on: linux, steps: [{run: echo done}]}}
`}},
		},
		{Ref: touchingRef, From: ":1", Files: []git.FastImportFile{{Path: "deploy/app.yml", Content: "app"}}},
		{Ref: laterRef, From: ":2", Files: []git.FastImportFile{{Path: "README.md", Content: "later"}}},
	}))
	defer func() {
		assert.NoError(t, git.RemoveRef(ctx, repo, touchingRef))
		assert.NoError(t, git.RemoveRef(ctx, repo, laterRef))
	}()
	headSHA, err := git.GetFullCommitID(ctx, repo, groupRef)
	require.NoError(t, err)
	touchingSHA, err := git.GetFullCommitID(ctx, repo, touchingRef)
	require.NoError(t, err)
	laterSHA, err := git.GetFullCommitID(ctx, repo, laterRef)
	require.NoError(t, err)

	// a later group whose own change alone is filtered out still runs for the group ahead
	notifier.MergeGroupChanged(ctx, doer, repo, &pull_model.MergeQueueEntry{GroupRef: laterRef, GroupHeadSHA: laterSHA, BaseSHA: touchingSHA, BaseBranch: repo.DefaultBranch}, api.HookMergeGroupChecksRequested, "")
	unittest.AssertCount(t, &actions_model.ActionRun{RepoID: repo.ID, Ref: laterRef, WorkflowID: "deploy.yml", Event: webhook_module.HookEventMergeGroup}, 1)
	unittest.AssertCount(t, &actions_model.ActionRun{RepoID: repo.ID, Ref: laterRef, WorkflowID: "build.yml", Event: webhook_module.HookEventMergeGroup}, 1)

	entry := &pull_model.MergeQueueEntry{GroupRef: groupRef, GroupHeadSHA: headSHA, BaseBranch: repo.DefaultBranch}
	notifier.MergeGroupChanged(ctx, doer, repo, entry, api.HookMergeGroupChecksRequested, "")
	runs, err := db.Find[actions_model.ActionRun](ctx, actions_model.FindRunOptions{RepoID: repo.ID, Ref: groupRef})
	require.NoError(t, err)
	require.Len(t, runs, 3)
	assert.Equal(t, webhook_module.HookEventMergeGroup, runs[0].Event)
	assert.Equal(t, webhook_module.HookEventCreate, runs[1].Event)
	assert.Equal(t, webhook_module.HookEventPush, runs[2].Event)
	assert.Equal(t, actions_model.StatusWaiting, runs[0].Status)
	push, err := runs[2].GetPushEventPayload()
	require.NoError(t, err)
	assert.Equal(t, 1, push.TotalCommits)
	unittest.AssertExistsAndLoadBean(t, &git_model.CommitStatus{RepoID: repo.ID, SHA: headSHA, Context: "queue.yml / check (merge_group)"})
	unittest.AssertExistsAndLoadBean(t, &git_model.CommitStatus{RepoID: repo.ID, SHA: headSHA, Context: "deploy.yml / e2e (merge_group)", State: commitstatus.CommitStatusSkipped})
	unittest.AssertExistsAndLoadBean(t, &git_model.CommitStatus{RepoID: repo.ID, SHA: headSHA, Context: "build.yml / test (merge_group)", State: commitstatus.CommitStatusSkipped})
	require.NoError(t, git.RemoveRef(ctx, repo, groupRef))
	notifier.MergeGroupChanged(ctx, doer, repo, entry, api.HookMergeGroupDestroyed, "merged")
	unittest.AssertCount(t, &actions_model.ActionRun{RepoID: repo.ID, Ref: groupRef}, 3)

	pr := unittest.AssertExistsAndLoadBean(t, &issues_model.PullRequest{ID: 2})
	require.NoError(t, pr.LoadIssue(ctx))
	pr.BaseBranch = "deleted"
	require.NoError(t, notify(ctx, newNotifyInput(repo, doer, webhook_module.HookEventPullRequest).
		WithPayload(&api.PullRequestPayload{Action: api.HookIssueDequeued}).
		WithPullRequest(pr)))

	pr.BaseBranch = repo.DefaultBranch
	pr.HasMerged, pr.Issue.IsClosed, pr.MergedCommitID = true, true, headSHA
	notifier.PullRequestMergeQueueChanged(ctx, doer, pr, api.HookIssueDequeued, issues_model.MergeQueueRemovedMerged)
	unittest.AssertCount(t, &actions_model.ActionRun{
		RepoID: repo.ID, WorkflowID: "queue.yml", Event: webhook_module.HookEventPullRequest,
		Ref: pr.GetGitHeadRefName(), CommitSHA: headSHA, WorkflowCommitSHA: headSHA,
	}, 1)
}
