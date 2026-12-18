package main

import (
	"strings"

	"github.com/gjtorikian/workgraph/workg/client"
)

// A reconciliation can only observe GitHub. The host matches the original
// merge receipt, URL and reviewed commit before saving evidence.
func reconcileChoices(s client.Snapshot) []obj {
	var result []obj
	for _, n := range s.Notices {
		if n["kind"] == "uncertain-effect" && n["canReconcile"] == true && val(n, "noticeId") != "" {
			result = append(result, n)
		}
	}
	return result
}

func noticeText(s client.Snapshot, n obj) string {
	text := flat(val(n, "summary"))
	if p := val(n, "projectId"); p != "" && !strings.Contains(text, s.Name(p)) {
		text = s.Name(p) + " · " + text
	}
	if n["kind"] != "uncertain-effect" {
		return text
	}
	if n["canReconcile"] == true {
		if len(reconcileChoices(s)) == 1 {
			return text + "\nR  Reconcile · verify on GitHub"
		}
		return text + "\n?  Reconcile · " + val(n, "noticeId")[:min(8, len(val(n, "noticeId")))]
	}
	if !strings.Contains(text, val(n, "noticeId")) {
		text += "\nInspect with workg command " + val(n, "noticeId")
	}
	return text
}

func reconcileSelection(s client.Snapshot, id string) (obj, error) {
	rows := reconcileChoices(s)
	if id != "" {
		for _, n := range rows {
			if val(n, "noticeId") == id {
				return n, nil
			}
		}
		return nil, fail(3, "No matching merge notice. Check workg command "+id+" for the original result.")
	}
	if len(rows) == 0 {
		return nil, fail(3, "No merge notice to reconcile. Use workg inbox to see host notices.")
	}
	if len(rows) > 1 {
		return nil, fail(3, "Several merge notices. Choose one with workg reconcile UUID from workg inbox.")
	}
	return rows[0], nil
}

func reconcile(uuid string) (obj, error) {
	return cli.Send(ctx, envelope(obj{"kind": "reconcile", "receiptId": uuid}))
}

func reconcileCommand(args []string) error {
	s, err := cli.Work(ctx, false)
	if err != nil {
		return err
	}
	n, err := reconcileSelection(s, strings.Join(args, ""))
	if err != nil {
		return err
	}
	r, err := reconcile(val(n, "noticeId"))
	if err != nil {
		return err
	}
	return receipt(r)
}
