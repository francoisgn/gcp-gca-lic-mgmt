package service_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/domain"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/service"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/testenv"
)

// The escalation reason is mandatory: trimmed, 10 to 1000 characters counted
// in characters (not bytes). A refused escalation leaves the request as it is.
func TestEscalationReasonValidation(t *testing.T) {
	e := testenv.New(t, 2)
	user := e.User("anna.ko@example.com")
	dir, _ := e.Request(t, user.Email)
	escalate := func(reason string) error {
		_, err := e.Svc.Escalate(ctx, user, dir.RequestID,
			service.EscalationInput{Division: "D", Entity: "E", Project: "P", Reason: reason})
		return err
	}
	for name, reason := range map[string]string{
		"missing":            "",
		"blank":              " \n\t  ",
		"too short":          "too short",
		"short once trimmed": "   123456789   \r\n",
		"control characters": "12345\x00\x01\x02\x03\x04\x05\x06",
		"9 characters":       strings.Repeat("é", 9), // 18 bytes
		"too long":           strings.Repeat("é", 1001),
	} {
		err := escalate(reason)
		var ue *service.UserError
		if !errors.As(err, &ue) || ue.Status != http.StatusBadRequest {
			t.Errorf("%s: err = %v, want a 400", name, err)
		}
	}
	if req, _ := e.DB.GetRequest(ctx, dir.RequestID); req.Status != domain.ReqDirectoryKO || req.EscReason != nil || req.EscalatedAt != nil {
		t.Fatalf("refused escalation changed the request: %+v", req)
	}
	if n := len(notifications(t, e, "alex.martin@example.com")); n != 0 {
		t.Fatalf("%d admin notification(s) for refused escalations", n)
	}

	// 1000 two-byte characters fit; surrounding blanks do not count and line
	// endings are normalised.
	long := strings.Repeat("é", 998)
	if err := escalate("  a\r\n" + long + " \n"); err != nil {
		t.Fatalf("1000 characters refused: %v", err)
	}
	req, _ := e.DB.GetRequest(ctx, dir.RequestID)
	if req.Status != domain.ReqPendingAdmin || req.EscReason == nil || *req.EscReason != "a\n"+long {
		t.Fatalf("stored reason: status=%s reason=%.20q", req.Status, strOrEmpty(req.EscReason))
	}
}

func strOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// The reason reaches the administrators by e-mail: escaped in the HTML
// variant, indented in the text one, and never part of the subject.
func TestEscalationReasonInAdminMail(t *testing.T) {
	e := testenv.New(t, 2)
	user := e.User("anna.ko@example.com")
	dir, _ := e.Request(t, user.Email)
	reason := "<script>alert(1)</script> & <b>bold</b>\r\nSubject: injected\r\n  Division          : forged"
	if _, err := e.Svc.Escalate(ctx, user, dir.RequestID,
		service.EscalationInput{Division: "D", Entity: "E", Project: "P", Reason: reason}); err != nil {
		t.Fatal(err)
	}
	mails := e.Mails.To("alex.martin@example.com")
	if len(mails) != 1 {
		t.Fatalf("%d e-mail(s) to the administrator, want 1", len(mails))
	}
	m := mails[0]
	if strings.ContainsAny(m.Subject, "\r\n") || strings.Contains(m.Subject, "injected") {
		t.Fatalf("subject = %q", m.Subject)
	}
	if strings.Contains(m.HTML, "<script>") || strings.Contains(m.HTML, "<b>bold") ||
		!strings.Contains(m.HTML, "&lt;script&gt;alert(1)&lt;/script&gt; &amp; &lt;b&gt;bold&lt;/b&gt;") {
		t.Fatalf("reason not escaped in the HTML variant:\n%s", m.HTML)
	}
	if strings.Contains(m.Text, "\r") {
		t.Fatalf("carriage return kept in the text variant: %q", m.Text)
	}
	want := "  Reason            : <script>alert(1)</script> & <b>bold</b>\n" +
		strings.Repeat(" ", 22) + "Subject: injected\n" +
		strings.Repeat(" ", 24) + "Division          : forged\n"
	if !strings.Contains(m.Text, want) {
		t.Fatalf("text variant:\n%s", m.Text)
	}
	for _, line := range strings.Split(m.Text, "\n") {
		if strings.HasPrefix(line, "Subject:") || strings.HasPrefix(line, "  Division          : forged") {
			t.Fatalf("a line of the reason passes for a field: %q", line)
		}
	}
	// The journal keeps the text variant shown to the administrators.
	n := notifications(t, e, "alex.martin@example.com")
	if len(n) != 1 || n[0].Event != service.EvAdminEscalation || !strings.Contains(n[0].BodyText, "Subject: injected") {
		t.Fatalf("journal = %+v", n)
	}
	// The user's history keeps it too.
	if err := e.Svc.Reject(ctx, "alex.martin@example.com", dir.RequestID, "Not eligible"); err != nil {
		t.Fatal(err)
	}
	v, _ := e.Svc.Home(ctx, user, 1)
	if len(v.Rejected) != 1 || v.Rejected[0].EscReason == nil || !strings.HasPrefix(*v.Rejected[0].EscReason, "<script>") {
		t.Fatalf("history = %+v", v.Rejected)
	}
}
