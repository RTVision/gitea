// Copyright 2016 The Gogs Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package structs

import (
	"encoding/json" //nolint:depguard // RawMessage preserves the durable operation journal in the API.
	"time"

	"gitea.dev/modules/commitstatus"
	"gitea.dev/modules/optional"
)

// PullRequestReviewDecision is the review policy result for a pull request.
//
// swagger:enum PullRequestReviewDecision
type PullRequestReviewDecision string

const (
	// PullRequestReviewApproved indicates that all enabled review gates pass.
	PullRequestReviewApproved PullRequestReviewDecision = "approved"
	// PullRequestReviewChangesRequested indicates an active official rejection.
	PullRequestReviewChangesRequested PullRequestReviewDecision = "changes-requested"
	// PullRequestReviewRequired indicates that an enabled review gate is unsatisfied.
	PullRequestReviewRequired PullRequestReviewDecision = "review-required"
)

// PullRequestChecksState is the combined state of the pull request's latest checks.
//
// swagger:enum PullRequestChecksState
type PullRequestChecksState string

const (
	// PullRequestChecksPassing indicates that at least one check passed and none failed or remain pending.
	PullRequestChecksPassing PullRequestChecksState = "passing"
	// PullRequestChecksFailing indicates that a check failed, errored, or warned.
	PullRequestChecksFailing PullRequestChecksState = "failing"
	// PullRequestChecksPending indicates that a check is still running or has an unknown state.
	PullRequestChecksPending PullRequestChecksState = "pending"
)

// PullRequest represents a pull request
type PullRequest struct {
	// The unique identifier of the pull request
	ID int64 `json:"id"`
	// The API URL of the pull request
	URL string `json:"url"`
	// The pull request number
	Index int64 `json:"number"`
	// The user who created the pull request
	Poster *User `json:"user"`
	// The title of the pull request
	Title string `json:"title"`
	// The description body of the pull request
	Body string `json:"body"`
	// The labels attached to the pull request
	Labels []*Label `json:"labels"`
	// The milestone associated with the pull request
	Milestone *Milestone `json:"milestone"`
	// The primary assignee of the pull request
	Assignee *User `json:"assignee"`
	// The list of users assigned to the pull request
	Assignees []*User `json:"assignees"`
	// The users requested to review the pull request
	RequestedReviewers []*User `json:"requested_reviewers"`
	// The teams requested to review the pull request
	RequestedReviewersTeams []*Team `json:"requested_reviewers_teams"`
	// The current state of the pull request
	State StateType `json:"state"`
	// Whether the pull request is a draft
	Draft bool `json:"draft"`
	// The review policy result when pull tracking summaries are enabled
	ReviewDecision *PullRequestReviewDecision `json:"review_decision,omitempty"`
	// The combined state of the pull request's latest checks when pull tracking summaries are enabled
	ChecksState *PullRequestChecksState `json:"checks_state,omitempty"`
	// Whether the pull request is scheduled to merge when checks succeed
	AutoMergeEnabled bool `json:"auto_merge_enabled"`
	// The merge method scheduled for auto-merge
	AutoMergeMethod string `json:"auto_merge_method,omitempty"`
	// Whether the pull request conversation is locked
	IsLocked bool `json:"is_locked"`
	// The number of comments on the pull request
	Comments int `json:"comments"`

	// number of review comments made on the diff of a PR review (not including comments on commits or issues in a PR)
	ReviewComments int `json:"review_comments,omitempty"`

	// The number of lines added in the pull request
	Additions *int `json:"additions,omitempty"`
	// The number of lines deleted in the pull request
	Deletions *int `json:"deletions,omitempty"`
	// The number of files changed in the pull request
	ChangedFiles *int `json:"changed_files,omitempty"`

	// The HTML URL to view the pull request
	HTMLURL string `json:"html_url"`
	// The URL to download the diff patch
	DiffURL string `json:"diff_url"`
	// The URL to download the patch file
	PatchURL string `json:"patch_url"`

	// Whether the conflict check passed and the pull request is not a draft
	Mergeable bool `json:"mergeable"`
	// Whether the pull request can be merged now, omitted in lists
	// enum: ["clean","dirty","blocked","unknown"]
	MergeableState string `json:"mergeable_state,omitempty"`
	// The combined state of the latest status checks, null if there are none
	// enum: ["pending","success","failure"]
	StatusCheckState *commitstatus.CommitStatusState `json:"status_check_state"`
	// The scheduled auto merge, null if the pull request is not scheduled to auto merge
	AutoMerge *PullRequestAutoMerge `json:"auto_merge"`
	// Whether the pull request has been merged
	HasMerged bool `json:"merged"`
	// swagger:strfmt date-time
	Merged *time.Time `json:"merged_at"`
	// The SHA of the merge commit
	MergedCommitID *string `json:"merge_commit_sha"`
	// The base branch SHA immediately before a server-managed merge, when recorded.
	MergedBaseCommitID string `json:"merge_base_commit_sha,omitempty"`
	MergedRepoID       int64  `json:"merged_repo_id,omitempty"`
	MergedBranch       string `json:"merged_branch,omitempty"`
	// The user who merged the pull request
	MergedBy *User `json:"merged_by"`
	// Whether maintainers can edit the pull request
	AllowMaintainerEdit bool `json:"allow_maintainer_edit"`

	// Information about the base branch
	Base *PRBranchInfo `json:"base"`
	// Information about the head branch
	Head *PRBranchInfo `json:"head"`
	// The merge base commit SHA
	MergeBase string `json:"merge_base"`

	// swagger:strfmt date-time
	Deadline *time.Time `json:"due_date"`

	// swagger:strfmt date-time
	Created *time.Time `json:"created_at"`
	// swagger:strfmt date-time
	Updated *time.Time `json:"updated_at"`
	// swagger:strfmt date-time
	Closed *time.Time `json:"closed_at"`

	// The pin order for the pull request
	PinOrder int `json:"pin_order"`
	// The version of the pull request content for optimistic locking
	ContentVersion int `json:"content_version"`
	// The stack containing this pull request, if any
	Stack *PullRequestStackRef `json:"stack,omitempty"`
}

// StackMode is how a stack's layers take parent updates
//
// swagger:enum StackMode
type StackMode string

const (
	// StackModeRebase replays layers onto their updated parents
	StackModeRebase StackMode = "rebase"
	// StackModeMerge merges updated parents into layers without force-pushing
	StackModeMerge StackMode = "merge"
)

// PullRequestStackRef identifies a pull request's position in a stack.
type PullRequestStackRef struct {
	Repository *Repository `json:"repository"`
	// The stack number
	Number int64 `json:"number"`
	// The number of pull requests in the stack
	Size int `json:"size"`
	// The one-based position of this pull request in the stack
	Position int `json:"position"`
	// How layers take parent updates
	Mode StackMode `json:"mode"`
	// The trunk branch and commit used for policy and workflow selection
	Base *PullRequestStackBase `json:"base"`
}

// PullRequestStackBase identifies the trunk of a pull request stack.
type PullRequestStackBase struct {
	Repository *Repository `json:"repository"`
	// The trunk branch
	Ref string `json:"ref"`
	// The trunk commit SHA
	Sha string `json:"sha"`
}

// PullRequestStack represents an ordered pull request stack.
type PullRequestStack struct {
	Repository *Repository `json:"repository"`
	// The stack number
	Number int64 `json:"number"`
	// The trunk branch
	Trunk string `json:"trunk"`
	// How layers take parent updates
	Mode StackMode `json:"mode"`
	// The stack lifecycle state
	State string `json:"state"`
	// The revision used for optimistic locking
	Revision int64 `json:"revision"`
	// The active background operation number, or zero
	ActiveOperation int64 `json:"active_operation"`
	// The ordered pull requests in the stack
	Entries []*PullRequestStackEntry `json:"entries"`
}

// PullRequestStackEntry represents one layer in a pull request stack.
type PullRequestStackEntry struct {
	// The stable one-based position in the stack
	Position int `json:"position"`
	// The pull request
	PullRequest *PullRequest `json:"pull_request"`
	// The parent pull request number, or zero when the trunk is the parent
	ParentPullRequest    int64                 `json:"parent_pull_request"`
	ParentPullRequestRef *PullRequestReference `json:"parent_pull_request_ref,omitempty"`
	// The last observed head commit SHA
	HeadSHA string `json:"head_sha"`
	// The saved replay boundary commit SHA; in merge mode, the parent head the layer last contained
	ParentSHA string `json:"parent_sha"`
	// The commit recorded after this layer landed
	LandedSHA string `json:"landed_sha,omitempty"`
}

// PullRequestStackOperation represents durable stack operation progress.
type PullRequestStackOperation struct {
	// The operation number
	Number int64 `json:"number"`
	// The stack number
	StackNumber int64 `json:"stack_number"`
	// The stack revision captured when the operation started
	ExpectedRevision int64 `json:"expected_revision"`
	// The operation kind
	Kind string `json:"kind"`
	// The operation state
	State string `json:"state"`
	// The selected final stack position
	ThroughPosition int `json:"through_position"`
	// The number of completed layers
	Completed int `json:"completed"`
	// The merge style for landing operations
	MergeStyle string `json:"merge_style,omitempty"`
	// The last operation error
	Error string `json:"error,omitempty"`
	// Persisted per-layer operation progress
	Journal json.RawMessage `json:"journal"`
	// swagger:strfmt date-time
	Created *time.Time `json:"created_at"`
	// swagger:strfmt date-time
	Updated *time.Time `json:"updated_at"`
}

// PullRequestReference identifies a pull request within its repository.
type PullRequestReference struct {
	RepositoryID int64 `json:"repository_id,omitempty"`
	PullRequest  int64 `json:"pull_request" binding:"Required"`
}

// CreatePullRequestStackOption creates a stack from an existing pull request chain.
type CreatePullRequestStackOption struct {
	// The stack trunk branch
	Trunk string `json:"trunk" binding:"Required"`
	// How layers take parent updates, fixed at creation; defaults to rebase
	Mode StackMode `json:"mode"`
	// Ordered pull request numbers, starting at the trunk
	PullRequests    []int64                `json:"pull_requests,omitempty"`
	PullRequestRefs []PullRequestReference `json:"pull_request_refs,omitempty"`
}

// EditPullRequestStackOption appends pull requests to a stack.
type EditPullRequestStackOption struct {
	// The expected stack revision
	Revision int64 `json:"revision" binding:"Required"`
	// Ordered pull request numbers to append
	PullRequests    []int64                `json:"pull_requests,omitempty"`
	PullRequestRefs []PullRequestReference `json:"pull_request_refs,omitempty"`
}

// InsertPullRequestStackOption inserts a pull request above the stack layer its base branch names.
type InsertPullRequestStackOption struct {
	// The expected stack revision
	Revision int64 `json:"revision" binding:"Required"`
	// The pull request number to insert; its base branch must be the trunk or an open layer's branch
	PullRequest    int64                 `json:"pull_request,omitempty"`
	PullRequestRef *PullRequestReference `json:"pull_request_ref,omitempty"`
}

// PullRequestStackRevisionOption identifies an expected stack revision.
type PullRequestStackRevisionOption struct {
	// The expected stack revision
	Revision int64 `json:"revision" binding:"Required"`
}

// PullRequestStackOperationOption starts a durable stack operation.
type PullRequestStackOperationOption struct {
	// The expected stack revision
	Revision int64 `json:"revision" binding:"Required"`
	// The final selected position; zero lands only the next open layer
	ThroughPosition int `json:"through_position"`
	// The merge style for a landing operation
	MergeStyle string `json:"merge_style,omitempty"`
}

// SynchronizePullRequestStackOption records validated heads after a local restack.
type SynchronizePullRequestStackOption struct {
	// The expected stack revision
	Revision int64 `json:"revision" binding:"Required"`
	// The ordered current heads and their saved parent boundaries
	Heads []PullRequestStackHead `json:"heads" binding:"Required"`
}

// PullRequestStackHead identifies one locally restacked layer.
type PullRequestStackHead struct {
	RepositoryID int64 `json:"repository_id,omitempty"`
	// The pull request number
	PullRequest int64 `json:"pull_request" binding:"Required"`
	// The exact current remote head SHA
	HeadSHA string `json:"head_sha" binding:"Required"`
	// The exact parent boundary used to build the layer
	ParentSHA string `json:"parent_sha" binding:"Required"`
}

// PullRequestStackCapabilities describes server-side stacked pull request support.
type PullRequestStackCapabilities struct {
	// Whether new stacks and operations may be created
	Enabled bool `json:"enabled"`
	// Supported durable operation kinds
	Operations []string `json:"operations"`
	// Supported stack modes
	Modes []StackMode `json:"modes"`
	// Supported merge styles for stack landing in rebase mode
	MergeStyles []string `json:"merge_styles"`
	// Supported merge styles for stack landing, by stack mode
	ModeMergeStyles map[string][]string `json:"mode_merge_styles"`
}

// PullRequestAutoMerge represents a pull request scheduled to auto merge when all checks succeed
type PullRequestAutoMerge struct {
	// The user who scheduled the auto merge
	EnabledBy *User `json:"enabled_by"`
	// The merge method that will be used, eg: "merge", "rebase", "rebase-merge", "squash", "fast-forward-only"
	MergeMethod string `json:"merge_method"`
	// The title of the resulting merge commit
	CommitTitle string `json:"commit_title"`
	// The message of the resulting merge commit
	CommitMessage string `json:"commit_message"`
}

// PRBranchInfo information about a branch
type PRBranchInfo struct {
	// The display name of the branch
	Name string `json:"label"`
	// The git reference of the branch
	Ref string `json:"ref"`
	// The commit SHA of the branch head
	Sha string `json:"sha"`
	// The unique identifier of the repository
	RepoID int64 `json:"repo_id"`
	// The repository information
	Repository *Repository `json:"repo"`
}

// ListPullRequestsOptions options for listing pull requests
type ListPullRequestsOptions struct {
	// The page number for pagination
	Page int `json:"page"`
	// The state filter for pull requests
	State string `json:"state"`
}

// CreatePullRequestOption options when creating a pull request
type CreatePullRequestOption struct {
	// The head branch for the pull request, it could be a branch name on the base repository or
	// a form like `<username>:<branch>` which refers to the user's fork repository's branch.
	Head string `json:"head" binding:"Required"`
	// The base branch for the pull request
	Base string `json:"base" binding:"Required"`
	// The title of the pull request
	Title string `json:"title" binding:"TrimSpace;Required"`
	// The description body of the pull request
	Body string `json:"body"`
	// The primary assignee username
	Assignee string `json:"assignee"`
	// The list of assignee usernames
	Assignees []string `json:"assignees"`
	// The milestone ID to assign to the pull request
	Milestone int64 `json:"milestone"`
	// The list of label IDs to assign to the pull request
	Labels []int64 `json:"labels"`
	// swagger:strfmt date-time
	Deadline optional.Option[*string] `json:"due_date,omitzero"`
	// The list of reviewer usernames
	Reviewers []string `json:"reviewers"`
	// The list of team reviewer names
	TeamReviewers []string `json:"team_reviewers"`
	// Whether maintainers can edit the pull request
	AllowMaintainerEdit *bool `json:"allow_maintainer_edit"`
}

// EditPullRequestOption options when modify pull request
type EditPullRequestOption struct {
	// The new title for the pull request
	Title string `json:"title" binding:"TrimSpace"`
	// The new description body for the pull request
	Body *string `json:"body"`
	// The new base branch for the pull request
	Base string `json:"base"`
	// The new primary assignee username
	Assignee string `json:"assignee"`
	// The new list of assignee usernames
	Assignees []string `json:"assignees"`
	// The new milestone ID for the pull request, use null to remove the milestone
	// swagger:type int64
	Milestone optional.Option[*int64] `json:"milestone,omitzero"`
	// The new list of label IDs for the pull request
	Labels []int64 `json:"labels"`
	// The new state for the pull request
	State *string `json:"state"`
	// Whether to mark the pull request as a draft
	Draft *bool `json:"draft"`
	// Deadline is the updated due date for the pull request, use null or empty string to remove the deadline
	// swagger:strfmt date-time
	Deadline optional.Option[*string] `json:"due_date,omitzero"`
	// Whether to remove the current deadline
	RemoveDeadline *bool `json:"unset_due_date"`
	// Whether to allow maintainer edits
	AllowMaintainerEdit *bool `json:"allow_maintainer_edit"`
	// The current version of the pull request content to detect conflicts during editing
	ContentVersion *int `json:"content_version"`
}

// ChangedFile store information about files affected by the pull request
type ChangedFile struct {
	// The name of the changed file
	Filename string `json:"filename"`
	// The previous filename if the file was renamed
	PreviousFilename string `json:"previous_filename,omitempty"`
	// The status of the file change (added, modified, deleted, etc.)
	Status string `json:"status"`
	// The number of lines added to the file
	Additions int `json:"additions"`
	// The number of lines deleted from the file
	Deletions int `json:"deletions"`
	// The total number of changes to the file
	Changes int `json:"changes"`
	// The HTML URL to view the file changes
	HTMLURL string `json:"html_url,omitempty"`
	// The API URL to get the file contents
	ContentsURL string `json:"contents_url,omitempty"`
	// The raw URL to download the file
	RawURL string `json:"raw_url,omitempty"`
}
