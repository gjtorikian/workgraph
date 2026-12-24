package main

import (
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gjtorikian/workgraph/workg/client"
)

func canPushEdits() bool {
	return cli != nil && slices.Contains(cli.Meta.Capabilities, "review-edit-push")
}

func projectQuestion(i client.Issue, text string) obj {
	return obj{"kind": "review-again", "target": i.Target, "projectId": i.Target.ProjectID, "headSha": i.PR.Head, "url": i.PR.URL, "instructions": text}
}

func canEditReview(i client.Issue) bool {
	return reviewTask(i) && supports(i, "review-edits") && i.Task.State == "delivered" &&
		(i.Task.ReviewContext != nil || i.Task.InspectedPull) &&
		!i.PR.Changed && i.PR.State != "CLOSED" && i.PR.State != "MERGED" &&
		len(i.Task.Paths) == 1 && reviewURL.MatchString(i.PR.URL) && reviewHead.MatchString(i.PR.Head) &&
		cli != nil && slices.Contains(cli.Meta.Commands, "review-edits")
}

func editUnavailable(i client.Issue) string {
	switch {
	case !reviewTask(i):
		return "Choose a completed review."
	case i.PR.State == "CLOSED" || i.PR.State == "MERGED":
		return "This PR is closed. Choose an open PR."
	case i.PR.Changed:
		return "New commits. Choose Review latest commit before editing."
	case i.Task.State != "delivered":
		return "Local edits need a completed review."
	case len(i.Task.Paths) != 1:
		return "Patch only. Use workg workspaces add PATH --name NAME and start a new review."
	case i.Task.ReviewContext == nil && !i.Task.InspectedPull:
		return "This review has no source commit. Start a new review of the PR."
	default:
		return "Read-only review. Check the host version and permissions with workg doctor."
	}
}

func editSource(edit client.Issue) *client.EditSource {
	if edit.Target.ProjectID != "tasks" || edit.Task == nil || edit.Task.Mode != "workflow" {
		return nil
	}
	return edit.Task.EditSource
}

func unfinishedEdit(i client.Issue) bool {
	if editSource(i) == nil || i.Status == "closed" || i.State == "done" {
		return false
	}
	switch i.Task.State {
	case "queued", "working", "decision":
		return true
	}
	return false
}

func fromReview(edit, review client.Issue) bool {
	src := editSource(edit)
	if src == nil || review.PR == nil || review.PR.Head == "" {
		return false
	}
	return src.IssueID == review.Target.IssueID && src.Head == review.PR.Head
}

// A read-only review describes GitHub. If there is one verified result in
// the archive, offer its saved diff separately from starting fresh edits.
func (m model) savedEdit(review client.Issue) (client.Issue, bool) {
	if m.review || m.offline || !reviewTask(review) || review.Target.ProjectID != "tasks" || review.Status == "closed" || review.PR.Changed {
		return client.Issue{}, false
	}
	var saved client.Issue
	for _, edit := range m.s.Issues {
		if !fromReview(edit, review) {
			continue
		}
		if edit.Status != "closed" {
			return client.Issue{}, false
		}
		if edit.Task.State == "verified" {
			if saved.Task != nil {
				return client.Issue{}, false
			}
			saved = edit
		}
	}
	return saved, saved.Task != nil
}

// An edit belongs to a specific review and commit. Never connect cards by
// their titles or by the PR URL alone. With several edits, e steps through
// each open checkout in a stable order and then returns to the review.
func (m model) linkedCard(i client.Issue) (client.Issue, string) {
	if m.review || m.offline || i.Target.ProjectID != "tasks" || i.Task == nil || (i.Status == "closed" && !hasLocalDiff(i)) {
		return client.Issue{}, ""
	}
	review := i
	if src := i.Task.EditSource; src != nil {
		n := slices.IndexFunc(m.s.Issues, func(r client.Issue) bool {
			return r.Target.ProjectID == "tasks" && r.Target.IssueID == src.IssueID
		})
		if n < 0 {
			return client.Issue{}, ""
		}
		review = m.s.Issues[n]
	}
	if !reviewTask(review) || review.Status == "closed" || review.PR.Head == "" {
		return client.Issue{}, ""
	}
	if src := i.Task.EditSource; src != nil && src.Head != review.PR.Head {
		return client.Issue{}, ""
	}
	if i.Status == "closed" {
		return review, "Original review"
	}
	var next client.Issue
	for _, edit := range m.s.Issues {
		if edit.Status == "closed" || !fromReview(edit, review) {
			continue
		}
		if i.Task.EditSource != nil && edit.Target.IssueID <= i.Target.IssueID {
			continue
		}
		if next.Task == nil || edit.Target.IssueID < next.Target.IssueID {
			next = edit
		}
	}
	if next.Task != nil {
		if i.Task.EditSource != nil {
			return next, "Next edit"
		}
		return next, "View edits"
	}
	if i.Task.EditSource != nil {
		return review, "Original review"
	}
	return client.Issue{}, ""
}

// Prefer an existing result to a prefilled edit request. Tab and the
// explicit Local edits menu action remain available for new instructions.
func (m model) editShortcut(i client.Issue) (client.Issue, string) {
	if linked, label := m.linkedCard(i); label != "" {
		return linked, label
	}
	if saved, ok := m.savedEdit(i); ok {
		return saved, "Saved edit"
	}
	return client.Issue{}, ""
}

// Move the selection before loading details or a diff. A refresh or reply
// must always target the checkout shown in the reading pane.
func (m *model) focusLinkedCard(linked client.Issue) tea.Cmd {
	m.selected, m.scroll, m.notice = linked.Target.Ref(), 0, ""
	m.detail = detail{}
	if linked.Status == "closed" {
		m.archive = true
	}
	if !slices.ContainsFunc(m.rows(), func(row client.Issue) bool { return row.Target.Ref() == m.selected }) {
		m.query, m.attention = "", false
	}
	return m.focusIssue()
}

func (m model) explicitEdit(i client.Issue) bool {
	return m.editing == "review-edits" || m.editing == "follow-up" && canSuggest(i) && (i.Attention == nil || i.Attention.Kind != "verified")
}

func priorEditRequest(i client.Issue, d detail) string {
	if i.Target == d.Issue.Target && len(d.Turns) > 1 {
		last := d.Turns[len(d.Turns)-1]
		if request := val(last, "input"); request != "" && last["editRequest"] == true && val(last, "headSha") == i.PR.Head {
			return request
		}
	}
	return ""
}

type editPreview struct {
	choice taskChoice
	err    error
}

func (m *model) beginReviewEdits(i client.Issue) tea.Cmd {
	m.editing = "review-edits"
	m.editChoice = nil
	if _, saved := m.savedEdit(i); saved {
		m.draft, m.draftCursor, m.notice = "", 0, ""
		return nil
	}
	if i.Target != m.detail.Issue.Target {
		// A fast 'e' can arrive before the cursor's debounced read.
		cmd := m.load()
		m.editPrefill = m.pending
		if m.editPrefill != nil {
			m.busy = true
			m.notice = "Reading the last request…"
		}
		return cmd
	}
	m.draft = priorEditRequest(i, m.detail)
	m.draftCursor = utf8.RuneCountInString(m.draft)
	m.notice = ""
	if m.draft != "" {
		return m.previewEdits(i, strings.TrimSpace(m.draft))
	}
	return nil
}

func (m *model) previewEdits(i client.Issue, request string) tea.Cmd {
	if !hasLocalEdits(i) {
		m.notice = editUnavailable(i) + " Nothing started."
		return nil
	}
	if canSuggest(i) {
		m.editing, m.feedback = "follow-up", false
		c := projectEditChoice(i, request)
		m.showEditChoice(c)
		return nil
	}
	m.editing = "review-edits"
	m.busy = true
	m.notice = "Checking the reviewed commit…"
	return func() tea.Msg {
		choice, err := reviewEditChoice(i, request)
		return editPreview{choice, err}
	}
}

func (m *model) startEdits(c taskChoice) tea.Cmd {
	m.editing = val(c.Action, "kind")
	if m.editing == "pr-actions" {
		c.Action = maps.Clone(c.Action)
		c.Action["confirmed"] = true
	}
	m.busy = true
	m.notice = "Starting local edits…"
	if c.confirm != "" {
		m.notice = "Sending confirmed action…"
	}
	if m.s.Demo {
		return func() tea.Msg { return sent{obj{"state": "applied", "summary": "Sample saved"}, nil} }
	}
	return sendReview(c.Action)
}

func (m *model) showEditChoice(c taskChoice) {
	m.editChoice = &c
	m.scroll = 0
	m.notice = "Preview only · no edits started"
}

func projectEditChoice(i client.Issue, request string) taskChoice {
	return taskChoice{Location: i.Target.Ref(), Action: obj{"kind": "follow-up", "target": i.Target, "instructions": request}}
}

func reviewEditChoice(i client.Issue, request string) (taskChoice, error) {
	if strings.TrimSpace(request) == "" {
		return taskChoice{}, fail(2, "Describe the changes to make.")
	}
	if canSuggest(i) && supports(i, "follow-up") {
		return projectEditChoice(i, request), nil
	}
	if !canEditReview(i) {
		return taskChoice{}, fail(4, editUnavailable(i))
	}
	var plans taskPlans
	err := cli.Post(ctx, "/task-plans", obj{"hostId": cli.Meta.HostID, "reviewTarget": i.Target, "description": request}, &plans)
	if err != nil {
		return taskChoice{}, err
	}
	if plans.HostID != cli.Meta.HostID || len(plans.Choices) != 1 || plans.Via != "" || !matchesEdit(plans.Choices[0], i, request) {
		return taskChoice{}, fail(4, "The review or checkout changed. Preview again.")
	}
	return plans.Choices[0], nil
}

func hasLocalEdits(i client.Issue) bool {
	return canEditReview(i) || canSuggest(i) && supports(i, "follow-up")
}

func (m model) validEdit(i client.Issue) bool {
	if m.editChoice == nil || i.Target != m.bound.Target || i.PR == nil || m.bound.PR == nil || i.PR.Head != m.bound.PR.Head || i.PR.URL != m.bound.PR.URL {
		return false
	}
	request := strings.TrimSpace(m.draft)
	if m.editChoice.confirm != "" {
		a := m.editChoice.Action
		if i.PR.Changed || i.PR.Head == "" || a["instructions"] != request {
			return false
		}
		if a["kind"] == "pr-actions" {
			proposal, _ := a["proposal"].(*pullProposal)
			return a["target"] == i.Target && proposal.matches(i) && proposal.Confirmation == m.editChoice.confirm
		}
		if head := a["pushReviewedHead"]; head != nil {
			if head != i.PR.Head || !canPushEdits() {
				return false
			}
			a = maps.Clone(a)
			delete(a, "pushReviewedHead")
			if reviewTask(i) {
				return matchesEdit(taskChoice{Action: a, Location: m.editChoice.Location}, i, request)
			}
		}
		return a["target"] == i.Target && a["kind"] == "follow-up" && supports(i, "follow-up")
	}
	if canSuggest(i) {
		a := m.editChoice.Action
		target, ok := a["target"].(client.Target)
		return ok && target == i.Target && supports(i, "follow-up") && a["kind"] == "follow-up" && a["instructions"] == request && a["pushReviewedHead"] == nil
	}
	return matchesEdit(*m.editChoice, i, request)
}

// A review can read committed snapshots of checkouts named in the reply.
func editReferences(a obj) string {
	refs, _ := a["references"].([]any)
	var lines []string
	for _, raw := range refs {
		ref, _ := raw.(obj)
		sha := val(ref, "commit")
		lines = append(lines, "Read-only reference · "+flat(val(ref, "path"))+" · "+sha[:min(12, len(sha))])
	}
	return strings.Join(lines, "\n")
}

func matchesEdit(c taskChoice, i client.Issue, request string) bool {
	a := c.Action
	t, _ := a["target"].(obj)
	if raw, present := a["references"]; present {
		refs, ok := raw.([]any)
		if !ok || len(refs) < 1 || len(refs) > 4 {
			return false
		}
		for _, value := range refs {
			ref, _ := value.(obj)
			path, _ := ref["path"].(string)
			if path == "" || !strings.Contains(request, path) || !reviewHead.MatchString(val(ref, "commit")) {
				return false
			}
		}
	}
	return canEditReview(i) && a["kind"] == "review-edits" && a["pushReviewedHead"] == nil && a["url"] == i.PR.URL && a["headSha"] == i.PR.Head &&
		a["instructions"] == request && t["projectId"] == i.Target.ProjectID && t["issueId"] == i.Target.IssueID && t["version"] == i.Target.Version &&
		c.Location == i.Task.Paths[0] && val(a, "workspaceVersion") != ""
}

func (m model) editPreviewLines(w int) []string {
	i := m.bound
	refs := editReferences(m.editChoice.Action)
	if title := m.editChoice.confirm; title != "" {
		if m.editChoice.Action["kind"] == "pr-actions" {
			lines := wrap("Confirm GitHub actions?", w)
			lines = append(lines, wrap(prLabel(i.PR)+" · "+i.PR.Head[:min(12, len(i.PR.Head))], w)...)
			lines = append(lines, wrap(title, w)...)
			lines = append(lines, "", accent.Render("Request"))
			return append(lines, wrap(m.draft, w)...)
		}
		lines := wrap(title+"?", w)
		lines = append(lines, wrap(prLabel(i.PR)+" · "+i.PR.Head[:min(12, len(i.PR.Head))], w)...)
		if refs != "" {
			lines = append(lines, wrap(refs, w)...)
		}
		return append(lines, wrap(m.draft, w)...)
	}
	lines := []string{accent.Render("Start local edits?")}
	lines = append(lines, wrap(prLabel(i.PR)+" · "+i.PR.Head[:min(8, len(i.PR.Head))], w)...)
	if refs != "" {
		lines = append(lines, wrap(refs, w)...)
	}
	lines = append(lines, "", accent.Render("Request"))
	lines = append(lines, wrap(m.draft, w)...)
	if canSuggest(i) {
		lines = append(lines, "", accent.Render("Project worktree"))
		lines = append(lines, wrap("Continue on "+i.Target.Ref()+" with project checks and independent review.", w)...)
		lines = append(lines, "")
		lines = append(lines, wrap("An explicit push request can update this PR after verification.", w)...)
		return lines
	}
	lines = append(lines, "", accent.Render("Separate checkout"))
	lines = append(lines, wrap("Copy the reviewed commit from "+m.editChoice.Location, w)...)
	lines = append(lines, "")
	lines = append(lines, wrap("Use the saved findings, run checks and get an independent review.", w)...)
	lines = append(lines, wrap("No push or PR.", w)...)
	return lines
}

// fix already starts work for a project PR. A review task needs the host's
// separate checkout plan instead of another message to its read-only worker.
func fixReview(i client.Issue, args []string) error {
	d, err := fetchDetail(ctx, i.Target, false)
	if err != nil {
		return err
	}
	if d.Issue.Target != i.Target {
		return fail(4, "Review changed. Refresh the issue.")
	}
	const allFindings = "Address each review finding and run checks. Do not merge, approve or post public comments."
	request := allFindings
	if len(args) > 0 {
		request, err = input(args, "Local edits")
		if err != nil {
			return err
		}
		request = strings.TrimSpace(request)
		if request == "" {
			return fail(2, "Describe the changes to make.")
		}
	} else if reviewTask(i) {
		if saved := priorEditRequest(i, d); saved != "" {
			request = saved
		}
	}
	var action obj
	var preview string
	location := i.Target.Ref()
	if reviewTask(i) {
		choice, err := reviewEditChoice(i, request)
		if err != nil {
			return err
		}
		action, location = choice.Action, choice.Location
		preview = prLabel(i.PR) + " · " + i.PR.Head[:8] + "\n" + request + "\nSeparate checkout from " + choice.Location + "\nLocal checks and independent review. No push or PR."
		if refs := editReferences(action); refs != "" {
			preview += "\n" + refs
		}
	} else {
		if d.Review == "" || i.PR != nil && i.PR.Changed {
			return fail(4, "No current review findings")
		}
		action = projectEditChoice(i, request).Action
		preview = d.Review + "\n" + request
	}
	if opt.preview {
		return listResult(obj{"hostId": cli.Meta.HostID, "action": action, "location": location}, preview)
	}
	show(preview)
	return send(envelope(action))
}
