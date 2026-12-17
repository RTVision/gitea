// Copyright 2019 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package issue

import (
	"context"

	"gitea.dev/models/db"
	issues_model "gitea.dev/models/issues"
	pull_model "gitea.dev/models/pull"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	notify_service "gitea.dev/services/notify"
)

// CloseIssue close an issue.
func CloseIssue(ctx context.Context, issue *issues_model.Issue, doer *user_model.User, commitID string) error {
	if err := checkPullNotLanding(ctx, issue); err != nil {
		return err
	}
	var comment *issues_model.Comment
	var stopwatchFinished bool
	if err := db.WithTx(ctx, func(ctx context.Context) error {
		var err error
		comment, err = issues_model.CloseIssue(ctx, issue, doer)
		if err != nil {
			if issues_model.IsErrDependenciesLeft(err) {
				if _, err := issues_model.FinishIssueStopwatch(ctx, doer, issue); err != nil {
					log.Error("Unable to stop stopwatch for issue[%d]#%d: %v", issue.ID, issue.Index, err)
				}
			}
			return err
		}

		stopwatchFinished, err = issues_model.FinishIssueStopwatch(ctx, doer, issue)
		return err
	}); err != nil {
		return err
	}

	// after the tx: publishing inside it would announce a change a rollback undoes
	if stopwatchFinished {
		notify_service.StopwatchChanged(ctx, doer)
	}

	notify_service.IssueChangeStatus(ctx, doer, commitID, issue, comment, true)

	return nil
}

// ReopenIssue reopen an issue.
// FIXME: If some issues dependent this one are closed, should we also reopen them?
func ReopenIssue(ctx context.Context, issue *issues_model.Issue, doer *user_model.User, commitID string) error {
	comment, err := issues_model.ReopenIssue(ctx, issue, doer)
	if err != nil {
		return err
	}

	notify_service.IssueChangeStatus(ctx, doer, commitID, issue, comment, false)

	return nil
}

// checkPullNotLanding refuses closing or deleting a pull request whose required landing may have applied it, as the
// queue must still merge it. It skips the queue's lock, so a landing dispatched at the same moment can still lose its
// pull request; reopening it lets the landing finish.
func checkPullNotLanding(ctx context.Context, issue *issues_model.Issue) error {
	if err := issue.LoadPullRequest(ctx); err != nil || issue.PullRequest == nil {
		return err
	}
	return pull_model.CheckPullNotLanding(ctx, issue.PullRequest.ID)
}
