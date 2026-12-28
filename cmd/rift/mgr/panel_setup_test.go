package mgr

import (
	"strings"
	"testing"

	"github.com/kariztun/rift/cmd/rift/panel"
)

func TestRandCredLengthAndCharset(t *testing.T) {
	const lower = "abcdefghjkmnpqrstuvwxyz23456789"
	const mixed = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	for i := 0; i < 40; i++ {
		u := randCred(7, false)
		if len(u) != 7 {
			t.Fatalf("user len = %d (%q)", len(u), u)
		}
		for _, r := range u {
			if !strings.ContainsRune(lower, r) {
				t.Fatalf("unexpected char %q in user %q", r, u)
			}
		}
		p := randCred(7, true)
		if len(p) != 7 {
			t.Fatalf("pass len = %d (%q)", len(p), p)
		}
		for _, r := range p {
			if !strings.ContainsRune(mixed, r) {
				t.Fatalf("unexpected char %q in pass %q", r, p)
			}
		}
	}
}

func TestPanelURLScheme(t *testing.T) {
	cfg := &panel.Config{Port: 31234, Path: "abcdefgh12345678", PlainHTTP: true}
	if u := panelURL(cfg); !strings.HasPrefix(u, "http://") || !strings.HasSuffix(u, ":31234/abcdefgh12345678/") {
		t.Fatalf("http panelURL = %q", u)
	}
	cfg.PlainHTTP = false
	if u := panelURL(cfg); !strings.HasPrefix(u, "https://") || !strings.HasSuffix(u, ":31234/abcdefgh12345678/") {
		t.Fatalf("https panelURL = %q", u)
	}
}

func TestPanelInteractiveCredsAndConditionalDisplay(t *testing.T) {
	InitColor(false, 8)
	NonInteractive = false
	cases := []struct {
		name     string
		stdin    string
		wantGenU bool
		wantGenP bool
		wantUser string
		wantPass string
	}{
		{"both blank auto-generates 7-char", "\r\r", true, true, "", ""},
		{"both custom hides both", "myadmin\rMyPass99\r", false, false, "myadmin", "MyPass99"},
		{"custom user blank pass shows pass only", "myadmin\r\r", false, true, "myadmin", ""},
		{"blank user custom pass shows user only", "\rMyPass99\r", true, false, "", "MyPass99"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			restore := feed(tc.stdin)
			defer restore()
			var user, pass string
			var genU, genP, ok bool
			promptOut := capture(t, func() {
				user, pass, genU, genP, ok = resolvePanelCreds(panelEnableOpts{PlainHTTP: true, Prompt: true}, true)
			})
			if !ok {
				t.Fatalf("resolvePanelCreds returned ok=false (out=%s)", promptOut)
			}
			if genU != tc.wantGenU || genP != tc.wantGenP {
				t.Fatalf("gen=(%v,%v), want (%v,%v)", genU, genP, tc.wantGenU, tc.wantGenP)
			}
			if tc.wantGenU && len(user) != 7 {
				t.Fatalf("auto user len = %d (%q)", len(user), user)
			}
			if !tc.wantGenU && user != tc.wantUser {
				t.Fatalf("user = %q, want %q", user, tc.wantUser)
			}
			if tc.wantGenP && len(pass) != 7 {
				t.Fatalf("auto pass len = %d (%q)", len(pass), pass)
			}
			if !tc.wantGenP && pass != tc.wantPass {
				t.Fatalf("pass = %q, want %q", pass, tc.wantPass)
			}

			// Verify password prompt never echoed plaintext password.
			if tc.wantPass != "" && strings.Contains(promptOut, tc.wantPass) {
				t.Fatalf("AskSecret echoed password in output:\n%s", promptOut)
			}

			cfg := &panel.Config{Port: 41234, Path: "secretpath123456", User: user, PlainHTTP: true}
			card := capture(t, func() { panelPrintSetup(cfg, genU, genP, pass) })

			if !strings.Contains(card, "Address") || !strings.Contains(card, ":41234/secretpath123456/") {
				t.Fatalf("card missing address:\n%s", card)
			}
			if tc.wantGenU {
				if !strings.Contains(card, "Username") || !strings.Contains(card, user) {
					t.Fatalf("card should display generated username %q:\n%s", user, card)
				}
			} else {
				if strings.Contains(card, "Username") || strings.Contains(card, user) {
					t.Fatalf("card must NOT display custom username %q:\n%s", user, card)
				}
			}
			if tc.wantGenP {
				if !strings.Contains(card, "Password") || !strings.Contains(card, pass) {
					t.Fatalf("card should display generated password %q:\n%s", pass, card)
				}
			} else {
				if strings.Contains(card, "Password") || strings.Contains(card, pass) {
					t.Fatalf("card must NOT display custom password %q:\n%s", pass, card)
				}
			}
		})
	}
}
