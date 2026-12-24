package main

import (
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gjtorikian/workgraph/workg/client"
)

// The host binds a PR preview to a card and commit. Only an explicit
// confirmation can turn it into a command.
type pullProposal struct {
	ID           string `json:"id"`
	URL          string `json:"url"`
	Head         string `json:"headSha"`
	Confirmation string `json:"confirmation"`
}

func (p *pullProposal) matches(i client.Issue) bool {
	return p != nil && p.ID != "" && strings.TrimSpace(p.Confirmation) != "" &&
		i.PR != nil && !i.PR.Changed && p.URL == i.PR.URL &&
		reviewHead.MatchString(p.Head) && p.Head == i.PR.Head && supports(i, "follow-up")
}

type followPlan struct {
	HostID   string        `json:"hostId"`
	Target   client.Target `json:"target"`
	Intent   string        `json:"intent"`
	Proposal *pullProposal `json:"proposal,omitempty"`
}

func planFollowUp(i client.Issue, text string) (followPlan, error) {
	var plan followPlan
	err := cli.Post(ctx, "/follow-up-plans", obj{"hostId": cli.Meta.HostID, "target": i.Target, "instructions": text}, &plan)
	if err != nil {
		return followPlan{}, err
	}
	if plan.HostID != cli.Meta.HostID || plan.Target != i.Target {
		return followPlan{}, fail(4, "The selected card changed. Refresh before sending.")
	}
	switch plan.Intent {
	case "work", "question", "reply", "draft-comment", "review", "deliver", "push", "edit-push", "cancel-push":
		return plan, nil
	case "pr-actions":
		if !plan.Proposal.matches(i) {
			return followPlan{}, fail(4, "The PR preview changed. Preview again.")
		}
		return plan, nil
	case "merge":
		return followPlan{}, fail(4, "Update workgraphd to preview and confirm the merge here. Nothing merged.")
	default:
		return followPlan{}, fail(4, "This reply needs a newer client. Reopen workg and try again. Nothing started.")
	}
}

func (plan followPlan) choice(i client.Issue, text string) (taskChoice, error) {
	if plan.Intent != "pr-actions" {
		return followChoice(i, text, plan.Intent)
	}
	p := plan.Proposal
	return taskChoice{Location: p.URL, confirm: p.Confirmation, Action: obj{
		"kind": "pr-actions", "target": i.Target, "instructions": text, "proposal": p,
	}}, nil
}

func followChoice(i client.Issue, text, intent string) (taskChoice, error) {
	c := projectEditChoice(i, text)
	switch intent {
	case "reply":
		c.Action["replyOnly"] = true
	case "draft-comment":
		// A draft request is a private follow-up. Only the operator can
		// submit the separate comment command with the reviewed body.
		if i.Task == nil || !supports(i, "follow-up") {
			return taskChoice{}, fail(4, "Select a task with one PR to draft a comment.")
		}
	case "question":
		if canSuggest(i) {
			if utf8.RuneCountInString(text) > 4000 {
				return taskChoice{}, fail(4, "Shorten your question to 4,000 characters.")
			}
			c.Action = projectQuestion(i, text)
		} else if i.Task == nil {
			return taskChoice{}, fail(4, "Use workg why for a read-only question. Nothing started.")
		}
	case "review":
		if !supports(i, "review-again") || i.PR == nil {
			return taskChoice{}, fail(4, "Choose the PR to review.")
		}
	case "work", "edit-push":
		if reviewTask(i) || canSuggest(i) {
			var err error
			c, err = reviewEditChoice(i, text)
			if err != nil {
				return taskChoice{}, err
			}
		}
		if intent == "edit-push" && i.PR != nil && i.PR.Head != "" && !i.PR.Changed {
			c.confirm = "Edit and push after checks and review"
		}
	case "push":
		c.confirm = "Push the verified change to this PR"
	case "cancel-push":
		c.confirm = "Cancel the queued push"
	default:
		return taskChoice{}, fail(4, "Choose an action first.")
	}
	if c.confirm != "" {
		if i.PR == nil || i.PR.Changed || i.PR.Head == "" {
			return taskChoice{}, fail(4, "Check the current PR first. Nothing pushed.")
		}
		if i.PR.HeadRepository != "" && i.PR.HeadBranch != "" && intent != "cancel-push" {
			destination := flat(i.PR.HeadRepository + ":" + i.PR.HeadBranch)
			if intent == "edit-push" {
				c.confirm = "Edit and push to " + destination + " after checks and review"
			} else {
				c.confirm = "Push the verified change to " + destination
			}
		}
		if intent == "edit-push" && (reviewTask(i) || canSuggest(i)) {
			if !canPushEdits() {
				return taskChoice{}, fail(4, "This host cannot push review edits.")
			}
			c.Action["pushReviewedHead"] = i.PR.Head
		} else {
			c.Action["operation"] = intent
		}
	}
	return c, nil
}

type plannedFollowUp struct {
	target       client.Target
	text, intent string
	choice       taskChoice
	err          error
}

func (m *model) planReply(i client.Issue, text string) tea.Cmd {
	m.busy, m.notice = true, "Interpreting follow-up with planner…"
	return func() tea.Msg {
		v := plannedFollowUp{target: i.Target, text: text}
		plan, err := planFollowUp(i, text)
		v.intent, v.err = plan.Intent, err
		if v.err == nil && v.intent != "deliver" {
			v.choice, v.err = plan.choice(i, text)
		}
		return v
	}
}

func (m *model) applyReply(v plannedFollowUp) tea.Cmd {
	m.busy = false
	if v.err != nil {
		m.notice = v.err.Error()
		return nil
	}
	i, ok := m.current()
	if !ok || (i.PR != nil && i.PR.Changed && v.intent != "review" && v.intent != "reply") || m.offline || m.section != "compose" || (m.editing != "follow-up" && !m.feedback) || i.Target != v.target || i.Target != m.bound.Target || strings.TrimSpace(m.draft) != v.text {
		m.notice = "Follow-up changed. Nothing started."
		return nil
	}
	if v.intent == "deliver" {
		return m.action("deliver")
	}
	if v.choice.confirm != "" {
		m.showEditChoice(v.choice)
		m.notice = "Confirm this action · Esc cancels"
		return nil
	}
	m.editing = val(v.choice.Action, "kind")
	m.feedback = m.editing == "review-again"
	m.busy = true
	m.notice = "Sending follow-up…"
	return sendReview(v.choice.Action)
}
