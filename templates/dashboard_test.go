package templates

import (
	"bytes"
	"context"
	"testing"
)

func TestDashboardAndUserInfoNilSafety(t *testing.T) {
	t.Run("UserInfo with nil values", func(t *testing.T) {
		var out bytes.Buffer
		if err := UserInfo(nil, nil, nil).Render(context.Background(), &out); err != nil {
			t.Fatalf("render UserInfo: %v", err)
		}
		html := out.String()
		assertContains(t, html, "Name: Unknown")
		assertContains(t, html, "Email: Unknown")
		assertContains(t, html, "Provider: Unknown")
	})

	t.Run("Dashboard with nil values", func(t *testing.T) {
		var out bytes.Buffer
		if err := Dashboard(nil, nil, nil).Render(context.Background(), &out); err != nil {
			t.Fatalf("render Dashboard: %v", err)
		}
		html := out.String()
		assertContains(t, html, "Name: Unknown")
		assertContains(t, html, `href="/auth/auth0/logout"`)
	})

	t.Run("Dashboard with populated values", func(t *testing.T) {
		name := "Robbie"
		email := "robert@litts.me"
		provider := "auth0"

		var out bytes.Buffer
		if err := Dashboard(&name, &email, &provider).Render(context.Background(), &out); err != nil {
			t.Fatalf("render Dashboard: %v", err)
		}
		html := out.String()
		assertContains(t, html, "Name: Robbie")
		assertContains(t, html, "Email: robert@litts.me")
		assertContains(t, html, "Provider: auth0")
		assertContains(t, html, `href="/auth/auth0/logout"`)
	})
}
