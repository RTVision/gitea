// Copyright 2020 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package convert

import (
	"context"
	"errors"
	"slices"
	"strings"

	git_model "gitea.dev/models/git"
	issues_model "gitea.dev/models/issues"
	"gitea.dev/models/organization"
	"gitea.dev/models/perm"
	access_model "gitea.dev/models/perm/access"
	pull_model "gitea.dev/models/pull"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unit"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/cache"
	"gitea.dev/modules/cachegroup"
	"gitea.dev/modules/commitstatus"
	"gitea.dev/modules/container"
	"gitea.dev/modules/git"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	api "gitea.dev/modules/structs"
	"gitea.dev/modules/util"
	"gitea.dev/services/gitdiff"
)

func toStatusCheckState(statuses []*git_model.CommitStatus) *commitstatus.CommitStatusState {
	combined := git_model.CalcCommitStatus(slices.DeleteFunc(slices.Clone(statuses), git_model.IsWorkflowDispatchStatus))
	if combined == nil {
		return nil
	}
	return &combined.State
}

func toAPIAutoMerge(ctx context.Context, autoMerge *pull_model.AutoMerge) *api.PullRequestAutoMerge {
	commitTitle, commitMessage, _ := strings.Cut(autoMerge.Message, "\n\n")
	return &api.PullRequestAutoMerge{
		EnabledBy:     ToUser(ctx, autoMerge.Doer, nil),
		MergeMethod:   string(autoMerge.MergeStyle),
		CommitTitle:   commitTitle,
		CommitMessage: commitMessage,
	}
}

func doerRepoPermission(ctx context.Context, repo *repo_model.Repository, doer *user_model.User) access_model.Permission {
	repoPerm, err := cache.GetWithContextCache(ctx, cachegroup.RepoUserPermission, access_model.RepoUserPermissionCacheKey(repo.ID, doer),
		func(ctx context.Context, _key string) (access_model.Permission, error) {
			return access_model.GetDoerRepoPermission(ctx, repo, doer)
		},
	)
	if err != nil {
		log.Error("GetDoerRepoPermission[%d]: %v", repo.ID, err)
		repoPerm.AccessMode = perm.AccessModeNone
	}
	return repoPerm
}

// ToAPIPullRequest hides a head repository the doer cannot see
func ToAPIPullRequest(ctx context.Context, pr *issues_model.PullRequest, doer *user_model.User) *api.PullRequest {
	return toAPIPullRequest(ctx, pr, doer, false, func(ctx context.Context, pr *issues_model.PullRequest) (*api.PullRequestStackRef, error) {
		return ToAPIPullRequestStackRef(ctx, pr, doer)
	}, nil)
}

// ToPayloadPullRequest keeps the head repository regardless of the doer, for webhook and Actions payloads
func ToPayloadPullRequest(ctx context.Context, pr *issues_model.PullRequest, doer *user_model.User) *api.PullRequest {
	return toAPIPullRequest(ctx, pr, doer, true, func(ctx context.Context, pr *issues_model.PullRequest) (*api.PullRequestStackRef, error) {
		return ToAPIPullRequestStackRef(ctx, pr, doer)
	}, nil)
}

// ToAPIPullRequestForNotification includes stack provenance for trusted internal events.
func ToAPIPullRequestForNotification(ctx context.Context, pr *issues_model.PullRequest) *api.PullRequest {
	return ToAPIPullRequestForNotificationWithDiff(ctx, pr, nil)
}

// ToAPIPullRequestForNotificationWithDiff uses the event's layer boundary and head when supplied.
func ToAPIPullRequestForNotificationWithDiff(ctx context.Context, pr *issues_model.PullRequest, diff *gitdiff.DiffCommonOptions) *api.PullRequest {
	return toAPIPullRequest(ctx, pr, nil, true, func(ctx context.Context, pr *issues_model.PullRequest) (*api.PullRequestStackRef, error) {
		return toAPIPullRequestStackRef(ctx, pr, nil, false)
	}, diff)
}

// toAPIPullRequest assumes following fields have been assigned with valid values:
// Required - Issue
// Optional - Merger
func toAPIPullRequest(ctx context.Context, pr *issues_model.PullRequest, doer *user_model.User, isPayload bool, stackRef func(context.Context, *issues_model.PullRequest) (*api.PullRequestStackRef, error), diff *gitdiff.DiffCommonOptions) *api.PullRequest {
	var (
		baseBranch string
		headBranch string
		baseCommit *git.Commit
		err        error
	)

	if err = pr.LoadIssue(ctx); err != nil {
		log.Error("pr.LoadIssue[%d]: %v", pr.ID, err)
		return nil
	}

	if err = pr.Issue.LoadRepo(ctx); err != nil {
		log.Error("pr.Issue.LoadRepo[%d]: %v", pr.ID, err)
		return nil
	}

	apiIssue := ToAPIIssue(ctx, doer, pr.Issue)
	if err := pr.LoadBaseRepo(ctx); err != nil {
		log.Error("GetRepositoryById[%d]: %v", pr.ID, err)
		return nil
	}

	if err := pr.LoadHeadRepo(ctx); err != nil {
		log.Error("GetRepositoryById[%d]: %v", pr.ID, err)
		return nil
	}

	repoUserPerm := doerRepoPermission(ctx, pr.BaseRepo, doer)

	apiPullRequest := &api.PullRequest{
		ID:             pr.ID,
		URL:            pr.Issue.HTMLURL(ctx),
		Index:          pr.Index,
		Poster:         apiIssue.Poster,
		Title:          apiIssue.Title,
		Body:           apiIssue.Body,
		Labels:         apiIssue.Labels,
		Milestone:      apiIssue.Milestone,
		Assignee:       apiIssue.Assignee,
		Assignees:      util.SliceNilAsEmpty(apiIssue.Assignees),
		State:          apiIssue.State,
		Draft:          pr.IsWorkInProgress(ctx),
		IsLocked:       apiIssue.IsLocked,
		Comments:       apiIssue.Comments,
		ReviewComments: pr.GetReviewCommentsCount(ctx),
		HTMLURL:        pr.Issue.HTMLURL(ctx),
		DiffURL:        pr.Issue.DiffURL(),
		PatchURL:       pr.Issue.PatchURL(),
		HasMerged:      pr.HasMerged,
		MergeBase:      pr.MergeBase,
		Mergeable:      pr.Mergeable(ctx),
		Deadline:       apiIssue.Deadline,
		Created:        pr.Issue.CreatedUnix.AsTimePtr(),
		Updated:        pr.Issue.UpdatedUnix.AsTimePtr(),
		Closed:         pr.Issue.ClosedUnix.AsTimePtr(),
		PinOrder:       util.Iif(apiIssue.PinOrder == -1, 0, apiIssue.PinOrder),
		ContentVersion: apiIssue.ContentVersion,

		// output "[]" rather than null to align to github outputs
		RequestedReviewers:      []*api.User{},
		RequestedReviewersTeams: []*api.Team{},

		AllowMaintainerEdit: pr.AllowMaintainerEdit,

		Base: &api.PRBranchInfo{
			Name:       pr.BaseBranch,
			Ref:        pr.BaseBranch,
			RepoID:     pr.BaseRepoID,
			Repository: ToRepo(ctx, pr.BaseRepo, repoUserPerm),
		},
		Head: &api.PRBranchInfo{
			Name:   pr.HeadBranch,
			Ref:    pr.GetGitHeadRefName(),
			RepoID: -1,
		},
	}
	scheduled, autoMerge, err := pull_model.GetScheduledMergeByPullID(ctx, pr.ID)
	if err != nil {
		log.Error("GetScheduledMergeByPullID[%d]: %v", pr.ID, err)
		if !scheduled { // A failed schedule read cannot establish the legacy enabled state.
			return nil
		}
	}
	if scheduled {
		setAPIPullRequestAutoMerge(ctx, apiPullRequest, autoMerge, err == nil && !pr.HasMerged && !pr.Issue.IsClosed)
	}

	if err = pr.LoadRequestedReviewers(ctx); err != nil {
		log.Error("LoadRequestedReviewers[%d]: %v", pr.ID, err)
		return nil
	}
	if err = pr.LoadRequestedReviewersTeams(ctx); err != nil {
		log.Error("LoadRequestedReviewersTeams[%d]: %v", pr.ID, err)
		return nil
	}

	for _, reviewer := range pr.RequestedReviewers {
		apiPullRequest.RequestedReviewers = append(apiPullRequest.RequestedReviewers, ToUser(ctx, reviewer, nil))
	}

	for _, reviewerTeam := range pr.RequestedReviewersTeams {
		convertedTeam, err := ToTeam(ctx, reviewerTeam, true)
		if err != nil {
			log.Error("LoadRequestedReviewersTeams[%d]: %v", pr.ID, err)
			return nil
		}

		apiPullRequest.RequestedReviewersTeams = append(apiPullRequest.RequestedReviewersTeams, convertedTeam)
	}

	gitRepo, err := git.OpenRepositoryFromContext(ctx, pr.BaseRepo)
	if err != nil {
		log.Error("OpenRepository[%s]: %v", pr.BaseRepo.FullName(), err)
		return nil
	}
	defer gitRepo.Close()

	exist, err := git_model.IsBranchExist(ctx, pr.BaseRepoID, pr.BaseBranch)
	if err != nil {
		log.Error("GetBranch[%s]: %v", pr.BaseBranch, err)
		return nil
	}

	if exist {
		baseCommit, err = gitRepo.GetBranchCommit(ctx, pr.BaseBranch)
		if err != nil && !git.IsErrNotExist(err) {
			log.Error("GetCommit[%s]: %v", baseBranch, err)
			return nil
		}

		if err == nil {
			apiPullRequest.Base.Sha = baseCommit.ID.String()
		}
	}

	if pr.Flow == issues_model.PullRequestFlowAGit {
		apiPullRequest.Head.Sha, err = gitRepo.GetRefCommitID(ctx, pr.GetGitHeadRefName())
		if err != nil && !git.IsErrNotExist(err) { // a migrated pull request may have no head
			log.Error("GetRefCommitID[%s]: %v", pr.GetGitHeadRefName(), err)
			return nil
		}
		apiPullRequest.Head.RepoID = pr.BaseRepoID
		apiPullRequest.Head.Repository = apiPullRequest.Base.Repository
		apiPullRequest.Head.Name = ""
	}

	if pr.HeadRepo != nil && pr.Flow == issues_model.PullRequestFlowGithub {
		var headRepoPerm access_model.Permission
		if pr.IsFromFork() {
			headRepoPerm = doerRepoPermission(ctx, pr.HeadRepo, doer)
		}

		// a hidden head repository is read from the base repository's PR ref
		headGitRepo := gitRepo
		exist = false
		if isPayload || pr.IsSameRepo() || headRepoPerm.HasAnyUnitAccessOrPublicAccess() {
			apiPullRequest.Head.RepoID = pr.HeadRepo.ID
			if pr.IsFromFork() { // not request-cached, a lingering cat-file would block deleting the fork on Windows
				apiPullRequest.Head.Repository = ToRepo(ctx, pr.HeadRepo, headRepoPerm)
				headGitRepo, err = git.OpenRepository(ctx, pr.HeadRepo)
				if err != nil {
					log.Error("OpenRepository[%s]: %v", pr.HeadRepo.FullName(), err)
					return nil
				}
				defer headGitRepo.Close()
			} else {
				apiPullRequest.Head.Repository = apiPullRequest.Base.Repository
			}

			exist, err = git_model.IsBranchExist(ctx, pr.HeadRepoID, pr.HeadBranch)
			if err != nil {
				log.Error("GetBranch[%s]: %v", pr.HeadBranch, err)
				return nil
			}
		}

		if !exist {
			headCommitID, err := headGitRepo.GetRefCommitID(ctx, apiPullRequest.Head.Ref)
			if err != nil && !git.IsErrNotExist(err) {
				log.Error("GetCommit[%s]: %v", pr.HeadBranch, err)
				return nil
			}
			if err == nil {
				apiPullRequest.Head.Sha = headCommitID
			}
		} else {
			commit, err := headGitRepo.GetBranchCommit(ctx, pr.HeadBranch)
			if err != nil && !git.IsErrNotExist(err) {
				log.Error("GetCommit[%s]: %v", headBranch, err)
				return nil
			}
			if err == nil {
				apiPullRequest.Head.Ref = pr.HeadBranch
				apiPullRequest.Head.Sha = commit.ID.String()
			}
		}
	}

	if diff != nil {
		apiPullRequest.MergeBase = diff.BeforeCommitID
		apiPullRequest.Head.Sha = diff.AfterCommitID
	} else if pr.HeadRepo != nil && pr.Flow == issues_model.PullRequestFlowGithub {
		diff = &gitdiff.DiffCommonOptions{BeforeCommitID: apiPullRequest.MergeBase, AfterCommitID: apiPullRequest.Head.Sha}
	}
	if diff != nil {
		diffShortStats, err := gitdiff.GetDiffShortStat(ctx, gitRepo, diff)
		if err != nil {
			log.Error("GetDiffShortStat: %v", err)
		} else {
			apiPullRequest.ChangedFiles = &diffShortStats.NumFiles
			apiPullRequest.Additions = &diffShortStats.TotalAddition
			apiPullRequest.Deletions = &diffShortStats.TotalDeletion
		}
	}

	if len(apiPullRequest.Head.Sha) == 0 && len(apiPullRequest.Head.Ref) != 0 {
		refs, err := gitRepo.GetRefsFiltered(ctx, apiPullRequest.Head.Ref)
		if err != nil {
			log.Error("GetRefsFiltered[%s]: %v", apiPullRequest.Head.Ref, err)
			return nil
		} else if len(refs) == 0 {
			log.Error("unable to resolve PR head ref")
		} else {
			apiPullRequest.Head.Sha = refs[0].Object.String()
		}
	}

	if apiPullRequest.Head.Sha != "" {
		if err := setPullRequestStatusCheckStates(ctx, issues_model.PullRequestList{pr}, []*api.PullRequest{apiPullRequest}, doer); err != nil {
			log.Error("setPullRequestStatusCheckStates[%d]: %v", pr.ID, err)
		}
	}

	if pr.HasMerged {
		apiPullRequest.Merged = pr.MergedUnix.AsTimePtr()
		apiPullRequest.MergedCommitID = &pr.MergedCommitID
		apiPullRequest.MergedBaseCommitID = pr.MergedBaseCommitID
		apiPullRequest.MergedRepoID = pr.MergedRepoID
		apiPullRequest.MergedBranch = pr.MergedBranch
		apiPullRequest.MergedBy = ToUser(ctx, pr.Merger, nil)
	}

	apiPullRequest.Stack, err = stackRef(ctx, pr)
	if err != nil && !errors.Is(err, util.ErrNotExist) {
		log.Error("ToAPIPullRequestStackRef[%d]: %v", pr.ID, err)
	}

	return apiPullRequest
}

func ToAPIPullRequests(ctx context.Context, baseRepo *repo_model.Repository, baseRepoPerm access_model.Permission, prs issues_model.PullRequestList, doer *user_model.User) ([]*api.PullRequest, error) {
	for _, pr := range prs {
		pr.BaseRepo = baseRepo
		if pr.BaseRepoID == pr.HeadRepoID {
			pr.HeadRepo = baseRepo
		}
	}

	// NOTE: load head repositories
	if err := prs.LoadRepositories(ctx); err != nil {
		return nil, err
	}
	issueList, err := prs.LoadIssues(ctx)
	if err != nil {
		return nil, err
	}

	if err := issueList.LoadLabels(ctx); err != nil {
		return nil, err
	}
	if err := issueList.LoadPosters(ctx); err != nil {
		return nil, err
	}
	if err := issueList.LoadAttachments(ctx); err != nil {
		return nil, err
	}
	if err := issueList.LoadMilestones(ctx); err != nil {
		return nil, err
	}
	if err := issueList.LoadAssignees(ctx); err != nil {
		return nil, err
	}
	if err = issueList.LoadPinOrder(ctx); err != nil {
		return nil, err
	}

	reviews, err := prs.LoadReviews(ctx)
	if err != nil {
		return nil, err
	}
	if err = reviews.LoadReviewers(ctx); err != nil {
		return nil, err
	}
	if err = reviews.LoadReviewersTeams(ctx); err != nil {
		return nil, err
	}

	reviewersMap := make(map[int64][]*user_model.User)
	reviewerTeamsMap := make(map[int64][]*organization.Team)
	for _, review := range reviews {
		if review.Reviewer != nil {
			reviewersMap[review.IssueID] = append(reviewersMap[review.IssueID], review.Reviewer)
		} else if review.ReviewerTeam != nil {
			reviewerTeamsMap[review.IssueID] = append(reviewerTeamsMap[review.IssueID], review.ReviewerTeam)
		}
	}

	mergers, err := user_model.GetUsersMapByIDs(ctx, container.FilterSlice(prs, func(pr *issues_model.PullRequest) (int64, bool) {
		return pr.MergerID, pr.HasMerged && pr.MergerID > 0
	}))
	if err != nil {
		return nil, err
	}

	reviewCounts, err := prs.LoadReviewCommentsCounts(ctx)
	if err != nil {
		return nil, err
	}

	gitRepo, err := git.OpenRepositoryFromContext(ctx, baseRepo)
	if err != nil {
		return nil, err
	}
	defer gitRepo.Close()

	apiRepo := ToRepo(ctx, baseRepo, baseRepoPerm)

	autoMerges, err := pull_model.GetScheduledMergeByPullIDs(ctx, container.FilterSlice(prs, func(pr *issues_model.PullRequest) (int64, bool) {
		return pr.ID, true
	}))
	if err != nil {
		return nil, err
	}

	baseBranchCache := make(map[string]*git_model.Branch)
	apiTeamCache := make(map[int64]*api.Team)
	apiPullRequests := make([]*api.PullRequest, 0, len(prs))
	for _, pr := range prs {
		apiIssue := ToAPIIssue(ctx, doer, pr.Issue)

		apiPullRequest := &api.PullRequest{
			ID:             pr.ID,
			URL:            pr.Issue.HTMLURL(ctx),
			Index:          pr.Index,
			Poster:         apiIssue.Poster,
			Title:          apiIssue.Title,
			Body:           apiIssue.Body,
			Labels:         apiIssue.Labels,
			Milestone:      apiIssue.Milestone,
			Assignee:       apiIssue.Assignee,
			Assignees:      apiIssue.Assignees,
			State:          apiIssue.State,
			Draft:          pr.IsWorkInProgress(ctx),
			IsLocked:       apiIssue.IsLocked,
			Comments:       apiIssue.Comments,
			ReviewComments: reviewCounts[pr.IssueID],
			HTMLURL:        pr.Issue.HTMLURL(ctx),
			DiffURL:        pr.Issue.DiffURL(),
			PatchURL:       pr.Issue.PatchURL(),
			HasMerged:      pr.HasMerged,
			MergeBase:      pr.MergeBase,
			Mergeable:      pr.Mergeable(ctx),
			Deadline:       apiIssue.Deadline,
			Created:        pr.Issue.CreatedUnix.AsTimePtr(),
			Updated:        pr.Issue.UpdatedUnix.AsTimePtr(),
			Closed:         pr.Issue.ClosedUnix.AsTimePtr(),
			PinOrder:       util.Iif(apiIssue.PinOrder == -1, 0, apiIssue.PinOrder),
			ContentVersion: apiIssue.ContentVersion,

			AllowMaintainerEdit: pr.AllowMaintainerEdit,

			Base: &api.PRBranchInfo{
				Name:       pr.BaseBranch,
				Ref:        pr.BaseBranch,
				RepoID:     pr.BaseRepoID,
				Repository: apiRepo,
			},
			Head: &api.PRBranchInfo{
				Name:   pr.HeadBranch,
				Ref:    pr.GetGitHeadRefName(),
				RepoID: -1,
			},
		}
		setAPIPullRequestAutoMerge(ctx, apiPullRequest, autoMerges[pr.ID], !pr.HasMerged && !pr.Issue.IsClosed)

		pr.RequestedReviewers = reviewersMap[pr.IssueID]
		for _, reviewer := range pr.RequestedReviewers {
			apiPullRequest.RequestedReviewers = append(apiPullRequest.RequestedReviewers, ToUser(ctx, reviewer, nil))
		}

		pr.RequestedReviewersTeams = reviewerTeamsMap[pr.IssueID]
		for _, reviewerTeam := range pr.RequestedReviewersTeams {
			convertedTeam, ok := apiTeamCache[reviewerTeam.ID]
			if !ok {
				convertedTeam, err = ToTeam(ctx, reviewerTeam, true)
				if err != nil {
					log.Error("LoadRequestedReviewersTeams[%d]: %v", pr.ID, err)
					return nil, err
				}
				apiTeamCache[reviewerTeam.ID] = convertedTeam
			}

			apiPullRequest.RequestedReviewersTeams = append(apiPullRequest.RequestedReviewersTeams, convertedTeam)
		}

		baseBranch, ok := baseBranchCache[pr.BaseBranch]
		if !ok {
			baseBranch, err = git_model.GetBranchExisting(ctx, baseRepo.ID, pr.BaseBranch)
			if err == nil {
				baseBranchCache[pr.BaseBranch] = baseBranch
			} else if !git_model.IsErrBranchNotExist(err) {
				return nil, err
			}
		}
		if baseBranch != nil {
			apiPullRequest.Base.Sha = baseBranch.CommitID
		}
		if pr.HeadRepoID == pr.BaseRepoID {
			apiPullRequest.Head.Repository = apiPullRequest.Base.Repository
		}

		// pull request head branch, both repository and branch could not exist
		if pr.HeadRepo != nil && pr.HeadRepoID != pr.BaseRepoID {
			if headRepoPerm := doerRepoPermission(ctx, pr.HeadRepo, doer); headRepoPerm.HasAnyUnitAccessOrPublicAccess() {
				apiPullRequest.Head.Repository = ToRepo(ctx, pr.HeadRepo, headRepoPerm)
			}
		}
		if apiPullRequest.Head.Repository != nil {
			apiPullRequest.Head.RepoID = pr.HeadRepo.ID
		}
		if pr.IsAgitFlow() {
			apiPullRequest.Head.Name = ""
		} else if apiPullRequest.Head.Repository != nil {
			exist, err := git_model.IsBranchExist(ctx, pr.HeadRepo.ID, pr.HeadBranch)
			if err != nil {
				log.Error("IsBranchExist[%d]: %v", pr.HeadRepo.ID, err)
				return nil, err
			}
			if exist && pr.HeadBranch != "" {
				apiPullRequest.Head.Ref = pr.HeadBranch
			}
		}
		apiPullRequest.Head.Sha, err = gitRepo.GetRefCommitID(ctx, pr.GetGitHeadRefName())
		if err != nil {
			log.Error("GetRefCommitID[%s]: %v", pr.GetGitHeadRefName(), err)
		}

		if len(apiPullRequest.Head.Sha) == 0 && len(apiPullRequest.Head.Ref) != 0 {
			refs, err := gitRepo.GetRefsFiltered(ctx, apiPullRequest.Head.Ref)
			if err != nil {
				log.Error("GetRefsFiltered[%s]: %v", apiPullRequest.Head.Ref, err)
				return nil, err
			} else if len(refs) == 0 {
				log.Error("unable to resolve PR head ref")
			} else {
				apiPullRequest.Head.Sha = refs[0].Object.String()
			}
		}

		if pr.HasMerged {
			apiPullRequest.Merged = pr.MergedUnix.AsTimePtr()
			apiPullRequest.MergedCommitID = &pr.MergedCommitID
			apiPullRequest.MergedBaseCommitID = pr.MergedBaseCommitID
			apiPullRequest.MergedRepoID = pr.MergedRepoID
			apiPullRequest.MergedBranch = pr.MergedBranch
			apiPullRequest.MergedBy = ToUser(ctx, user_model.GetPossibleUserFromMap(pr.MergerID, mergers), nil)
		}

		// Do not provide "ChangeFiles/Additions/Deletions" for the PR list, because the "diff" is quite slow
		// If callers are interested in these values, they should do a separate request to get the PR details
		if apiPullRequest.ChangedFiles != nil || apiPullRequest.Additions != nil || apiPullRequest.Deletions != nil {
			setting.PanicInDevOrTesting("ChangedFiles/Additions/Deletions should not be set in PR list")
		}

		apiPullRequests = append(apiPullRequests, apiPullRequest)
	}

	if err := setPullRequestStatusCheckStates(ctx, prs, apiPullRequests, doer); err != nil {
		return nil, err
	}
	return apiPullRequests, nil
}

func setPullRequestStatusCheckStates(ctx context.Context, prs issues_model.PullRequestList, converted []*api.PullRequest, doer *user_model.User) error {
	targets, err := issues_model.ResolvePullRequestPolicyTargets(ctx, prs)
	if err != nil {
		return err
	}
	byRepo := make(map[int64][]*api.PullRequest)
	for _, pr := range converted {
		if pr.Head.Sha != "" {
			repoID := targets[pr.ID].RepoID
			byRepo[repoID] = append(byRepo[repoID], pr)
		}
	}
	for repoID, group := range byRepo {
		if repoID != group[0].Base.RepoID {
			repo, err := repo_model.GetRepositoryByID(ctx, repoID)
			if repo_model.IsErrRepoNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			permission, err := access_model.GetDoerRepoPermission(ctx, repo, doer)
			if err != nil {
				return err
			}
			if !permission.CanRead(unit.TypeCode) || !permission.CanRead(unit.TypePullRequests) {
				continue
			}
		}
		headSHAs := container.FilterSlice(group, func(pr *api.PullRequest) (string, bool) {
			return pr.Head.Sha, true
		})
		statusMap, err := git_model.GetLatestCommitStatusForRepoCommitIDs(ctx, repoID, headSHAs)
		if err != nil {
			return err
		}
		for _, pr := range group {
			pr.StatusCheckState = toStatusCheckState(statusMap[pr.Head.Sha])
		}
	}
	return nil
}

func setAPIPullRequestAutoMerge(ctx context.Context, apiPullRequest *api.PullRequest, scheduledMerge *pull_model.AutoMerge, includeDetails bool) {
	if scheduledMerge == nil {
		return
	}
	apiPullRequest.AutoMergeEnabled = true
	apiPullRequest.AutoMergeMethod = string(scheduledMerge.MergeStyle)
	if includeDetails {
		apiPullRequest.AutoMerge = toAPIAutoMerge(ctx, scheduledMerge)
	}
}
