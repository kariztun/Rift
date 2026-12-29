package panel

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func toPersianDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(rune('\u06F0' + (r - '0')))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func TestVerifyTOTPPersianAndArabicDigits(t *testing.T) {
	sec := NewTOTPSecret()
	now := time.Now()
	code := codeAt(sec, now)
	fa := toPersianDigits(code[:3]) + " " + toPersianDigits(code[3:])
	if _, ok := VerifyTOTP(sec, fa, now, 0); !ok {
		t.Fatalf("Persian digits + space failed: %q", fa)
	}
	// Arabic-Indic digits with dash
	ar := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return rune('\u0660' + (r - '0'))
		}
		return r
	}, code[:3]+"-"+code[3:])
	if _, ok := VerifyTOTP(sec, ar, now, 0); !ok {
		t.Fatalf("Arabic-Indic digits + dash failed: %q", ar)
	}
}

func TestNormConfirm(t *testing.T) {
	if got := normConfirm("  NL-CHAMELEON\u200f "); got != "nl-chameleon" {
		t.Fatalf("got %q", got)
	}
	if got := normConfirm("tun-\u06F1\u06F2"); got != "tun-12" {
		t.Fatalf("got %q", got)
	}
}

func TestLastLinkRetryWithGraceDoesNotReplayFail(t *testing.T) {
	fakePaired = true
	resetFakeCalls()
	setFakeKharej([]Kharej{{Host: "203.0.113.20", Via: []string{"t1"}, Online: true}})
	defer func() { fakePaired = false; setFakeKharej(nil) }()
	sec := NewTOTPSecret()
	s, _ := newTestServer(t, sec)
	s.kh = fakeBE{}.Kharej()
	ck := signIn(t, s, codeAt(sec, time.Now()))
	// First call returns 409 lastlink (grants single-use reauth grace for the immediate retry)
	nextCode := codeAt(sec, time.Now().Add(30*time.Second))
	body1 := fmt.Sprintf(`{"password":"correct horse battery","code":%q}`, nextCode)
	w1 := do(s, "POST", api+"tunnels/t1/delete", body1, xr, ck)
	if w1.Code != 409 || !strings.Contains(w1.Body.String(), "lastlink") {
		t.Fatalf("expected 409 lastlink, got %d %s", w1.Code, w1.Body)
	}
	// Retry with normalized uppercase name + same code succeeds immediately via single-use grace
	body2 := fmt.Sprintf(`{"password":"correct horse battery","code":%q,"confirm":" T1 "}`, nextCode)
	w2 := do(s, "POST", api+"tunnels/t1/delete", body2, xr, ck)
	if w2.Code != 200 || !strings.Contains(w2.Body.String(), `"job"`) {
		t.Fatalf("expected 200 async job on lastlink retry, got %d %s", w2.Code, w2.Body)
	}
	// Grace was single-use: a third call with the same code MUST be rejected as replay (403)
	w3 := do(s, "POST", api+"tunnels/t1/delete", body2, xr, ck)
	if w3.Code != 403 {
		t.Fatalf("expected 403 after grace consumed, got %d %s", w3.Code, w3.Body)
	}
}
