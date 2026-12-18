// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package issues

import (
	"context"
	"crypto/sha256"
	"fmt"

	"gitea.dev/models/db"
	"gitea.dev/modules/util"
)

func ReleaseStackBranchClaims(ctx context.Context, stackID int64) error {
	var claims []*StackBranchClaim
	if err := db.GetEngine(ctx).Where("stack_id = ?", stackID).Find(&claims); err != nil {
		return err
	}
	for _, claim := range claims {
		key := fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "history:%d:%d", stackID, claim.PullRequestID)))
		if _, err := db.GetEngine(ctx).ID(claim.ID).Cols("branch_key").Update(&StackBranchClaim{BranchKey: key}); err != nil {
			return err
		}
	}
	return nil
}

var ErrBranchInStack = util.ErrorWrap(util.ErrPermissionDenied, "branch belongs to an open pull request stack; finish or unstack it before deleting or renaming branches")

func CheckStackBranchMutation(ctx context.Context, repoID int64, branch string) error {
	used, err := db.GetEngine(ctx).Where("repo_id = ? AND trunk_branch = ? AND state = ?", repoID, branch, StackStateOpen).Exist(new(PullRequestStack))
	if err != nil {
		return err
	}
	if !used {
		used, err = db.GetEngine(ctx).Table("stack_branch_claim").
			Join("INNER", "pull_request_stack", "pull_request_stack.id = stack_branch_claim.stack_id").
			Where("stack_branch_claim.branch_key = ? AND pull_request_stack.state = ?", StackBranchKey(repoID, branch), StackStateOpen).
			Exist(new(StackBranchClaim))
		if err != nil {
			return err
		}
	}
	if !used {
		used, err = IsStackMirrorBranch(ctx, repoID, branch)
		if err != nil {
			return err
		}
	}
	if used {
		return ErrBranchInStack
	}
	return nil
}

var ErrStackMirrorBranch = util.ErrorWrap(util.ErrPermissionDenied, "branch mirrors a fork layer of an open pull request stack; push to the layer's source branch instead")

// IsStackMirrorBranch reports whether an open stack maintains the branch as a copy of a fork layer's head.
func IsStackMirrorBranch(ctx context.Context, repoID int64, branch string) (bool, error) {
	return db.GetEngine(ctx).Table("stack_entry").
		Join("INNER", "pull_request_stack", "pull_request_stack.id = stack_entry.stack_id").
		Where("pull_request_stack.repo_id = ? AND pull_request_stack.state = ? AND stack_entry.mirror_branch = ?", repoID, StackStateOpen, branch).
		Exist(new(StackEntry))
}

// StackMirrorBranchPrefix starts the name of every stack repository branch mirroring a fork layer.
const StackMirrorBranchPrefix = "stack/pr-"

// GetStackMirrorSource returns the fork layer an open stack mirrors to the branch, or nil if it mirrors none.
func GetStackMirrorSource(ctx context.Context, repoID int64, branch string) (*PullRequest, error) {
	var entry StackEntry
	has, err := db.GetEngine(ctx).Table("stack_entry").
		Join("INNER", "pull_request_stack", "pull_request_stack.id = stack_entry.stack_id").
		Where("pull_request_stack.repo_id = ? AND pull_request_stack.state = ? AND stack_entry.mirror_branch = ?", repoID, StackStateOpen, branch).
		Cols("stack_entry.pull_request_id").Get(&entry)
	if err != nil || !has {
		return nil, err
	}
	return GetPullRequestByID(ctx, entry.PullRequestID)
}

// OpenStackLayer locates a layer of an open stack.
type OpenStackLayer struct {
	StackID  int64
	Position int
	IsTop    bool `xorm:"-"`
}

// GetOpenStackLayerByBranch finds the open stack layer whose pull request heads the branch.
func GetOpenStackLayerByBranch(ctx context.Context, repoID int64, branch string) (*OpenStackLayer, error) {
	layer := new(OpenStackLayer)
	has, err := db.GetEngine(ctx).Table("stack_branch_claim").
		Join("INNER", "pull_request_stack", "pull_request_stack.id = stack_branch_claim.stack_id").
		Join("INNER", "stack_entry", "stack_entry.stack_id = stack_branch_claim.stack_id AND stack_entry.pull_request_id = stack_branch_claim.pull_request_id").
		Where("stack_branch_claim.branch_key = ? AND pull_request_stack.state = ?", StackBranchKey(repoID, branch), StackStateOpen).
		Select("stack_branch_claim.stack_id, stack_entry.position").
		Get(layer)
	if err != nil || !has {
		return nil, err
	}
	above, err := db.GetEngine(ctx).Where("stack_id = ? AND position > ?", layer.StackID, layer.Position).Exist(new(StackEntry))
	layer.IsTop = !above
	return layer, err
}

// ResolveStackRootBranch follows open layer heads and fork mirrors within the stack's repository.
func ResolveStackRootBranch(ctx context.Context, stack *PullRequestStack) (string, error) {
	// Read the links together so concurrent stack edits cannot splice two chains.
	var layers []struct {
		TrunkBranch  string
		HeadRepoID   int64
		HeadBranch   string
		MirrorBranch string
	}
	err := db.GetEngine(ctx).Table("stack_entry").
		Join("INNER", "pull_request_stack", "pull_request_stack.id = stack_entry.stack_id").
		Join("INNER", "stack_branch_claim", "stack_branch_claim.stack_id = stack_entry.stack_id AND stack_branch_claim.pull_request_id = stack_entry.pull_request_id").
		Join("INNER", "pull_request", "pull_request.id = stack_entry.pull_request_id").
		Join("INNER", "issue", "issue.id = pull_request.issue_id").
		Where("pull_request_stack.repo_id = ? AND pull_request_stack.state = ?", stack.RepoID, StackStateOpen).
		And("pull_request.has_merged = ? AND issue.is_closed = ?", false, false).
		Select("pull_request_stack.trunk_branch, pull_request.head_repo_id, pull_request.head_branch, stack_entry.mirror_branch").
		Find(&layers)
	if err != nil {
		return "", err
	}
	parents := make(map[string]string, len(layers))
	for _, layer := range layers {
		if layer.HeadRepoID == stack.RepoID {
			parents[layer.HeadBranch] = layer.TrunkBranch
		} else if layer.MirrorBranch != "" {
			parents[layer.MirrorBranch] = layer.TrunkBranch
		}
	}
	branch := stack.TrunkBranch
	seen := map[string]bool{}
	for parents[branch] != "" {
		if seen[branch] {
			return stack.TrunkBranch, nil // a cycle has no outer trunk
		}
		seen[branch] = true
		branch = parents[branch]
	}
	return branch, nil
}
