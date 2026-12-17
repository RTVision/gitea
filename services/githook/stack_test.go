// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package githook

import (
	"net/http"
	"testing"

	"gitea.dev/models/db"
	issues_model "gitea.dev/models/issues"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unittest"
	"gitea.dev/modules/git"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPreReceiveStackBranchDeletion(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1})
	stack := &issues_model.PullRequestStack{RepoID: repo.ID, TrunkBranch: "release", State: issues_model.StackStateOpen, Revision: 1}
	require.NoError(t, db.Insert(t.Context(), stack))
	require.NoError(t, db.Insert(t.Context(), &issues_model.StackBranchClaim{StackID: stack.ID, PullRequestID: 1, BranchKey: issues_model.StackBranchKey(repo.ID, "layer")}))
	for _, branch := range []string{"release", "layer", "unrelated"} {
		t.Run(branch, func(t *testing.T) {
			ctx := &preReceiveContext{
				Context:                t.Context(),
				PreReceiveOptions:      &PreReceiveOptions{Repo: repo},
				canWriteCodeUnitCached: new(true),
			}
			err := preReceiveBranch(ctx, "1111111111111111111111111111111111111111", git.ObjectFormatFromName(repo.ObjectFormatName).EmptyObjectID().String(), git.RefNameFromBranch(branch))
			if branch == "unrelated" {
				assert.NoError(t, err)
			} else {
				assertUserError(t, err, http.StatusForbidden, "finish or unstack")
			}
		})
	}
}
