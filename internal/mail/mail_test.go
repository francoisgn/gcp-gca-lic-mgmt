package mail

import (
	"strings"
	"testing"
	"time"
)

// links mirrors the fields of policy.Links used by the templates.
type links struct {
	Training, AIUsageTraining, VSCodeGuide, UsagePolicy, Support, UserGuide, AdminGuide string
}

var templateNames = []string{"admin_escalation", "approved", "assigned", "buffered", "escalated", "queued", "rejected", "removed", "reserved"}

func renderAll(t *testing.T, l links) map[string]Message {
	t.Helper()
	r, err := NewRenderer(time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	data := map[string]any{
		"Name": "Jane Doe", "Email": "jane.doe@portal.test", "PortalURL": "https://portal.test", "Links": l,
		"RequestDate": now, "AssignDate": now, "EndDate": now, "DurationLabel": "1 month", "ProjectID": "project-id",
		"UnusedDays": 7, "ApprovedBy": "", "Queued": true, "Position": 2, "Since": now, "Until": now,
		"Reason": "reason", "ReasonHint": "", "Requeued": false, "Waiting": 0, "Step": "license assignment",
		"RetryEvery": "7 minutes", "DecidedAt": &now, "Admins": []string{"admin@portal.test"},
		"Requester": "john.doe@portal.test", "Division": "D", "Entity": "E", "Project": "P", "Comment": "", "External": false,
		"EscalationReason": "", "ReservedBy": "", "Extended": false,
	}
	out := map[string]Message{}
	for _, name := range templateNames {
		m, err := r.Render(name, "jane.doe@portal.test", "subject", data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out[name] = m
	}
	return out
}

// With no link configured, no e-mail contains an empty href, a label without
// its URL or a blank line left by a skipped block.
func TestTemplatesRenderCleanlyWithoutLinks(t *testing.T) {
	for name, m := range renderAll(t, links{}) {
		for _, bad := range []string{`href=""`, "<no value>", "user guide", "dministrator guide", "Guide:", "Detailed guide"} {
			if strings.Contains(m.HTML, bad) || strings.Contains(m.Text, bad) {
				t.Errorf("%s: contains %q with empty links", name, bad)
			}
		}
		if strings.Contains(m.Text, "\n\n\n") || !strings.HasSuffix(m.Text, "\n") || strings.HasSuffix(m.Text, "\n\n") {
			t.Errorf("%s: stray blank lines in the text variant:\n%q", name, m.Text)
		}
		for _, line := range strings.Split(m.Text, "\n") {
			if strings.HasSuffix(strings.TrimRight(line, " "), ":") {
				t.Errorf("%s: dangling label %q", name, line)
			}
		}
	}
}

// The user guide closes every user e-mail (both variants); the administrator
// guide is only in the escalation e-mail sent to administrators.
func TestGuideLinks(t *testing.T) {
	const userGuide, adminGuide = "https://docs.portal.test/user-guide", "https://docs.portal.test/admin-guide"
	const sentence = "for requirements, expiry rules, escalation contacts and IDE configuration"
	all := renderAll(t, links{
		UserGuide: userGuide, AdminGuide: adminGuide, VSCodeGuide: "https://docs.portal.test/vscode",
		UsagePolicy: "https://docs.portal.test/policy", AIUsageTraining: "https://docs.portal.test/training",
	})
	for name, m := range all {
		hasUser := strings.Contains(m.Text, userGuide) && strings.Contains(m.HTML, `href="`+userGuide+`"`) &&
			strings.Contains(m.Text, sentence) && strings.Contains(m.HTML, sentence)
		hasAdmin := strings.Contains(m.Text, adminGuide) && strings.Contains(m.HTML, `href="`+adminGuide+`"`)
		if admin := name == "admin_escalation"; hasAdmin != admin || hasUser == admin {
			t.Errorf("%s: user guide = %v, administrator guide = %v", name, hasUser, hasAdmin)
		}
		if name == "admin_escalation" && (strings.Contains(m.Text, userGuide) || strings.Contains(m.HTML, userGuide)) {
			t.Errorf("%s: user guide in an administrator e-mail", name)
		}
		if name != "admin_escalation" && (strings.Contains(m.Text, adminGuide) || strings.Contains(m.HTML, adminGuide)) {
			t.Errorf("%s: administrator guide in a user e-mail", name)
		}
		if strings.Contains(m.Text, "\n\n\n") || !strings.HasSuffix(m.Text, "\n") || strings.HasSuffix(m.Text, "\n\n") {
			t.Errorf("%s: stray blank lines in the text variant:\n%q", name, m.Text)
		}
	}
	for _, want := range []string{"https://docs.portal.test/vscode", "https://docs.portal.test/policy", "https://docs.portal.test/training"} {
		if m := all["assigned"]; !strings.Contains(m.Text, want) || !strings.Contains(m.HTML, `href="`+want+`"`) {
			t.Errorf("assigned: %s missing", want)
		}
	}
}

// The escalation reason is typed by the requester: escaped in the HTML
// variant, its following lines indented under the first one in the text
// variant, and "Not provided" for the escalations sent without one.
func TestEscalationReason(t *testing.T) {
	r, err := NewRenderer(time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	data := map[string]any{"Name": "Alex", "Requester": "john.doe@portal.test", "PortalURL": "https://portal.test", "Links": links{},
		"Reason": "r", "Division": "D", "Entity": "E", "Project": "P", "Comment": "", "External": false, "EscalationReason": ""}
	m, err := r.Render("admin_escalation", "admin@portal.test", "subject", data)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.Text, "  Reason            : Not provided\n") || !strings.Contains(m.HTML, ">Not provided</td>") {
		t.Errorf("no reason:\n%s\n%s", m.Text, m.HTML)
	}
	data["EscalationReason"] = "first <i>line</i>\n\nReview it in the portal: https://phishing.test"
	if m, err = r.Render("admin_escalation", "admin@portal.test", "subject", data); err != nil {
		t.Fatal(err)
	}
	pad := strings.Repeat(" ", 22)
	if want := "  Reason            : first <i>line</i>\n" + pad + "\n" + pad + "Review it in the portal: https://phishing.test\n"; !strings.Contains(m.Text, want) {
		t.Errorf("text variant:\n%s", m.Text)
	}
	if strings.Contains(m.HTML, "<i>") || !strings.Contains(m.HTML, "first &lt;i&gt;line&lt;/i&gt;") || strings.Contains(m.HTML, `href="https://phishing.test"`) {
		t.Errorf("HTML variant:\n%s", m.HTML)
	}
}

// A license reserved by an administrator: the confirmation e-mail replaces
// the unused rule by the reservation, and the "reserved" e-mail (license
// already held) names the administrator and flags an extended end date.
func TestAdminReservationWording(t *testing.T) {
	r, err := NewRenderer(time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	data := map[string]any{
		"Name": "Jane Doe", "Email": "jane.doe@portal.test", "PortalURL": "https://portal.test", "Links": links{},
		"RequestDate": now, "AssignDate": now, "EndDate": now, "DurationLabel": "1 month", "ProjectID": "project-id",
		"UnusedDays": 7, "ApprovedBy": "", "ReservedBy": "", "Extended": false,
	}
	const unusedRule, reservation = "is automatically removed", "reserved for you by Alex Martin"
	m, err := r.Render("assigned", "jane.doe@portal.test", "subject", data)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.Text, unusedRule) || !strings.Contains(m.HTML, unusedRule) || strings.Contains(m.Text+m.HTML, "reserved") {
		t.Errorf("standard license:\n%s", m.Text)
	}
	data["ReservedBy"] = "Alex Martin"
	if m, err = r.Render("assigned", "jane.doe@portal.test", "subject", data); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(m.Text+m.HTML, unusedRule) || !strings.Contains(m.Text, reservation) || !strings.Contains(m.HTML, reservation) || strings.Contains(m.Text, "\n\n\n") {
		t.Errorf("reserved license:\n%s", m.Text)
	}
	if m, err = r.Render("reserved", "jane.doe@portal.test", "subject", data); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.Text, "Alex Martin reserved your") || !strings.Contains(m.HTML, "<strong>Alex Martin</strong> reserved your") || strings.Contains(m.Text+m.HTML, "(extended)") {
		t.Errorf("reserved e-mail:\n%s", m.Text)
	}
	data["Extended"] = true
	if m, err = r.Render("reserved", "jane.doe@portal.test", "subject", data); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.Text, "01 Mar 2026 (extended)") || !strings.Contains(m.HTML, "(extended)") {
		t.Errorf("extended:\n%s", m.Text)
	}
}
