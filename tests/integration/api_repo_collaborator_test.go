// Copyright 2022 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package integration

import (
	"net/http"
	"strconv"
	"testing"

	auth_model "gitea.dev/models/auth"
	"gitea.dev/models/db"
	issues_model "gitea.dev/models/issues"
	"gitea.dev/models/organization"
	"gitea.dev/models/perm"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	api "gitea.dev/modules/structs"
	"gitea.dev/modules/test"
	"gitea.dev/services/mailer"
	sender_service "gitea.dev/services/mailer/sender"
	repo_service "gitea.dev/services/repository"
	"gitea.dev/tests"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPIRepoCollaboratorPermission(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	repo2 := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 2})
	repo2Owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: repo2.OwnerID})

	user4 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 4})
	user5 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 5})
	user10 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 10})
	user11 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 11})
	user34 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 34})

	testCtx := NewAPITestContext(t, repo2Owner.Name, repo2.Name, auth_model.AccessTokenScopeWriteRepository)

	var mailedTo []string
	defer test.MockVariableValue(&mailer.SendAsync, func(msgs ...*sender_service.Message) {
		for _, msg := range msgs {
			mailedTo = append(mailedTo, msg.To)
		}
	})()

	t.Run("RepoOwnerShouldBeOwner", func(t *testing.T) {
		req := NewRequestf(t, "GET", "/api/v1/repos/%s/%s/collaborators/%s/permission", repo2Owner.Name, repo2.Name, repo2Owner.Name).
			AddTokenAuth(testCtx.Token)
		resp := MakeRequest(t, req, http.StatusOK)

		repoPermission := DecodeJSON(t, resp, &api.RepoCollaboratorPermission{})

		assert.Equal(t, api.AccessLevelNameOwner, repoPermission.Permission)
	})

	for _, testCase := range []struct {
		name       string
		mode       perm.AccessMode
		permission api.AccessLevelName
	}{
		{"Read", perm.AccessModeRead, api.AccessLevelNameRead},
		{"Write", perm.AccessModeWrite, api.AccessLevelNameWrite},
		{"Admin", perm.AccessModeAdmin, api.AccessLevelNameAdmin},
	} {
		t.Run("CollaboratorWith"+testCase.name+"Access", func(t *testing.T) {
			t.Run("AddUserAsCollaboratorWith"+testCase.name+"Access", doAPIAddCollaborator(testCtx, user4.Name, testCase.mode))

			req := NewRequestf(t, "GET", "/api/v1/repos/%s/%s/collaborators/%s/permission", repo2Owner.Name, repo2.Name, user4.Name).
				AddTokenAuth(testCtx.Token)
			resp := MakeRequest(t, req, http.StatusOK)

			repoPermission := DecodeJSON(t, resp, &api.RepoCollaboratorPermission{})

			assert.Equal(t, testCase.permission, repoPermission.Permission)
		})
	}
	assert.Equal(t, []string{user4.EmailTo()}, mailedTo) // later PUTs only change the permission

	t.Run("CollaboratorNotFound", func(t *testing.T) {
		req := NewRequestf(t, "GET", "/api/v1/repos/%s/%s/collaborators/%s/permission", repo2Owner.Name, repo2.Name, "non-existent-user").
			AddTokenAuth(testCtx.Token)
		MakeRequest(t, req, http.StatusNotFound)
		MakeRequest(t, NewRequest(t, "GET", "/api/v1/repos/user2/repo2/collaborators/user31/permission").AddTokenAuth(testCtx.Token), http.StatusNotFound)
	})

	t.Run("CollaboratorBlocked", func(t *testing.T) {
		ctx := NewAPITestContext(t, repo2Owner.Name, repo2.Name, auth_model.AccessTokenScopeWriteRepository)
		ctx.ExpectedCode = http.StatusForbidden
		doAPIAddCollaborator(ctx, user34.Name, perm.AccessModeAdmin)(t)
	})

	for _, readOwnPermission := range []bool{true, false} {
		t.Run("CollaboratorCanQueryItsPermissions", func(t *testing.T) {
			t.Run("AddUserAsCollaboratorWithReadAccess", doAPIAddCollaborator(testCtx, user5.Name, perm.AccessModeRead))

			_session := loginUser(t, user5.Name)
			_testCtx := NewAPITestContext(t, user5.Name, repo2.Name, auth_model.AccessTokenScopeReadRepository)

			req := NewRequestf(t, "GET", "/api/v1/repos/%s/%s/collaborators/%s/permission", repo2Owner.Name, repo2.Name, user5.Name).
				AddTokenAuth(_testCtx.Token)
			resp := _session.MakeRequest(t, req, http.StatusOK)

			repoPermission := DecodeJSON(t, resp, &api.RepoCollaboratorPermission{})

			assert.Equal(t, api.AccessLevelNameRead, repoPermission.Permission)

			if readOwnPermission {
				t.Run("CollaboratorCanReadOwnPermission", func(t *testing.T) {
					session := loginUser(t, user5.Name)
					token := getTokenForLoggedInUser(t, session, auth_model.AccessTokenScopeReadRepository)

					req = NewRequestf(t, "GET", "/api/v1/repos/%s/%s/collaborators/%s/permission", repo2Owner.Name, repo2.Name, user5.Name).AddTokenAuth(token)
					resp = MakeRequest(t, req, http.StatusOK)

					repoCollPerm := DecodeJSON(t, resp, &api.RepoCollaboratorPermission{})

					assert.Equal(t, api.AccessLevelNameRead, repoCollPerm.Permission)
				})
			}
		})
	}

	t.Run("RepoAdminCanQueryACollaboratorsPermissions", func(t *testing.T) {
		t.Run("AddUserAsCollaboratorWithAdminAccess", doAPIAddCollaborator(testCtx, user10.Name, perm.AccessModeAdmin))
		t.Run("AddUserAsCollaboratorWithReadAccess", doAPIAddCollaborator(testCtx, user11.Name, perm.AccessModeRead))

		_session := loginUser(t, user10.Name)
		_testCtx := NewAPITestContext(t, user10.Name, repo2.Name, auth_model.AccessTokenScopeReadRepository)

		req := NewRequestf(t, "GET", "/api/v1/repos/%s/%s/collaborators/%s/permission", repo2Owner.Name, repo2.Name, user11.Name).
			AddTokenAuth(_testCtx.Token)
		resp := _session.MakeRequest(t, req, http.StatusOK)

		repoPermission := DecodeJSON(t, resp, &api.RepoCollaboratorPermission{})

		assert.Equal(t, api.AccessLevelNameRead, repoPermission.Permission)

		req = NewRequestf(t, "GET", "/api/v1/repos/%s/%s/collaborators/%s/permission", repo2Owner.Name, repo2.Name, repo2Owner.Name).
			AddTokenAuth(_testCtx.Token)
		repoPermission = DecodeJSON(t, MakeRequest(t, req, http.StatusOK), &api.RepoCollaboratorPermission{})
		assert.Equal(t, repo2Owner.Name, repoPermission.User.UserName)
		assert.Empty(t, repoPermission.User.LoginName)
	})
}

func TestAPIRepositoryDelete(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	t.Run("AdminNoPermToDeleteRepo", func(t *testing.T) {
		owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
		org := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 3})
		doer := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 28})
		teams, err := organization.GetUserOrgTeams(t.Context(), org.ID, doer.ID)
		require.NoError(t, err)
		require.Len(t, teams, 1)

		team := teams[0]
		assert.Equal(t, perm.AccessModeAdmin, team.AccessMode)
		assert.True(t, team.CanCreateOrgRepo)
		token := getUserToken(t, doer.Name, auth_model.AccessTokenScopeWriteRepository)

		unrelatedRepo, err := repo_service.CreateRepository(t.Context(), owner, org, repo_service.CreateRepoOptions{Name: "unrelated-admin-team"})
		require.NoError(t, err)

		targetRepo, err := repo_service.CreateRepository(t.Context(), owner, org, repo_service.CreateRepoOptions{Name: "target-admin-team"})
		require.NoError(t, err)
		require.NoError(t, repo_service.TeamAddRepository(t.Context(), team, targetRepo))

		req := NewRequest(t, "DELETE", "/api/v1/repos/"+unrelatedRepo.FullName()).AddTokenAuth(token)
		MakeRequest(t, req, http.StatusForbidden)
		unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: unrelatedRepo.ID})

		req = NewRequest(t, "DELETE", "/api/v1/repos/"+targetRepo.FullName()).AddTokenAuth(token)
		MakeRequest(t, req, http.StatusNoContent)
		unittest.AssertNotExistsBean(t, &repo_model.Repository{ID: targetRepo.ID})
	})

	t.Run("ActiveStack", func(t *testing.T) {
		main := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 10})
		fork := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 11})
		pull := unittest.AssertExistsAndLoadBean(t, &issues_model.PullRequest{ID: 3, BaseRepoID: main.ID, HeadRepoID: fork.ID})
		stack := &issues_model.PullRequestStack{RepoID: main.ID, TrunkBranch: "master", State: issues_model.StackStateOpen, Revision: 1}
		require.NoError(t, db.Insert(t.Context(), stack))
		entry := &issues_model.StackEntry{StackID: stack.ID, PullRequestID: pull.ID, Position: 1}
		require.NoError(t, db.Insert(t.Context(), entry))
		op := &issues_model.StackOperation{StackID: stack.ID, ActorID: 1, ExpectedRevision: stack.Revision, Kind: "land", State: "queued"}
		require.NoError(t, issues_model.CreateStackOperation(t.Context(), op))
		session := loginUser(t, "user1")
		token := getTokenForLoggedInUser(t, session, auth_model.AccessTokenScopeWriteRepository)
		message := "Finish or cancel the stack operation before deleting this repository."
		for _, target := range []*repo_model.Repository{main, fork} {
			response := MakeRequest(t, NewRequest(t, http.MethodDelete, "/api/v1/repos/"+target.FullName()).AddTokenAuth(token), http.StatusConflict)
			assert.Equal(t, message, (*DecodeJSON(t, response, &map[string]string{}))["message"])
			for _, req := range []*RequestWrapper{
				NewRequestWithValues(t, http.MethodPost, "/"+target.FullName()+"/settings", map[string]string{"action": "delete", "repo_name": target.FullName()}),
				NewRequestWithValues(t, http.MethodPost, "/-/admin/repos/delete", map[string]string{"id": strconv.FormatInt(target.ID, 10)}),
			} {
				response := session.MakeRequest(t, req, http.StatusConflict)
				body := DecodeJSON(t, response, &map[string]string{})
				assert.Equal(t, message, (*body)["errorMessage"])
				assert.Equal(t, "text", (*body)["renderFormat"])
			}
			for _, repo := range []*repo_model.Repository{main, fork} {
				unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: repo.ID})
			}
			unittest.AssertExistsAndLoadBean(t, &issues_model.PullRequestStack{ID: stack.ID, ActiveOperationID: op.ID, Revision: stack.Revision})
			unittest.AssertExistsAndLoadBean(t, &issues_model.StackEntry{ID: entry.ID})
			unittest.AssertExistsAndLoadBean(t, &issues_model.StackOperation{ID: op.ID, State: "queued"})
			assert.False(t, unittest.AssertExistsAndLoadBean(t, &issues_model.Issue{ID: pull.IssueID}).IsClosed, "blocked deletion keeps the fork pull request open")
		}
	})
}

func TestAPIRepoCollaboratorsPublicOnlyToken(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	limitedUser := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 33})
	require.Equal(t, api.VisibleTypeLimited, limitedUser.Visibility)
	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1})
	for _, collaborator := range []*user_model.User{limitedUser, unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 4})} {
		require.NoError(t, repo_service.AddOrUpdateCollaborator(t.Context(), repo, collaborator, perm.AccessModeWrite))
	}

	for _, list := range []string{"collaborators", "assignees", "reviewers"} {
		getNames := func(scopes ...auth_model.AccessTokenScope) (names []string, total string) {
			resp := MakeRequest(t, NewRequest(t, "GET", "/api/v1/repos/user2/repo1/"+list).AddTokenAuth(getUserToken(t, "user2", scopes...)), http.StatusOK)
			for _, user := range DecodeJSON(t, resp, []*api.User{}) {
				names = append(names, user.UserName)
			}
			return names, resp.Header().Get("X-Total-Count")
		}
		names, _ := getNames(auth_model.AccessTokenScopeReadRepository)
		assert.Contains(t, names, "user4")
		assert.Contains(t, names, limitedUser.Name)
		names, total := getNames(auth_model.AccessTokenScopeReadRepository, auth_model.AccessTokenScopePublicOnly)
		assert.Contains(t, names, "user4")
		assert.NotContains(t, names, limitedUser.Name)
		if list == "collaborators" {
			assert.Equal(t, "1", total)
		}
	}
}
