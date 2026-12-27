package api

import (
	"net/http"
	"net/url"
	"testing"
	"testing/synctest"
	"time"
)

func startLogin(t *testing.T, h *harness) (string, *http.Cookie) {
	t.Helper()
	rec := h.do(http.MethodGet, "/auth/login?connector=local", "", false)
	location, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || rec.Code != http.StatusFound || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("expected a non-cacheable login redirect")
	}
	state := location.Query().Get("state")
	cookies := rec.Result().Cookies()
	if state == "" || len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].Path != "/auth/callback" {
		t.Fatal("missing sign-in state or callback cookie")
	}
	return state, cookies[0]
}

func TestIndependentLoginTabs(t *testing.T) {
	h := newAccountHarness(t, &fakeDeployer{})
	first, a := startLogin(t, h)
	second, b := startLogin(t, h)
	if a.Name == b.Name || first == second {
		t.Fatal("starting a second login would overwrite the first")
	}

	// A cancellation exercises state and cookie checks without a live provider.
	callback := func(state string, cookie *http.Cookie, want string) {
		t.Helper()
		rec := doWithCookie(h, http.MethodGet, "/auth/callback?error=access_denied&state="+state, "", cookie)
		if got := rec.Header().Get("Location"); got != "/login?error="+want {
			t.Fatalf("unexpected callback redirect %q", got)
		}
		if want == "access_denied" {
			cleared := rec.Result().Cookies()
			if len(cleared) != 1 || cleared[0].Name != cookie.Name || cleared[0].MaxAge >= 0 {
				t.Fatal("completed callback must clear its own cookie")
			}
		}
	}
	callback(first, b, "state+mismatch")
	callback(first, &http.Cookie{Name: a.Name, Value: b.Value}, "state+mismatch")
	callback(first, a, "access_denied")
	callback(first, a, "login+expired")
	callback(second, b, "access_denied")
}

func TestAbandonedLoginExpires(t *testing.T) {
	h := newAccountHarness(t, &fakeDeployer{})
	synctest.Test(t, func(t *testing.T) {
		state, _ := startLogin(t, h)
		time.Sleep(oidcStateTTL + time.Second)
		if _, exists := h.srv.oidcStates.Load(state); exists {
			t.Fatal("abandoned login remained in memory")
		}
	})
}
