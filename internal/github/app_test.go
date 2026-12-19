package github

import (
	"context"
	"crypto"
	"encoding/base64"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
}

func TestJWTRoundTrip(t *testing.T) {
	app := New("123456", testKey(t), "", "slipway-test")
	token, err := app.JWT(time.Unix(1_700_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("expected 3 parts, got %d", len(parts))
	}
	// The signature must verify with the public key derived from the same private key.
	key, _ := parseKey(app.PrivateKey)
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig); err != nil {
		t.Fatalf("signature does not verify: %v", err)
	}
	claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var c map[string]any
	if err := json.Unmarshal(claims, &c); err != nil {
		t.Fatal(err)
	}
	if c["iss"] != "123456" {
		t.Fatalf("iss = %v", c["iss"])
	}
}

func TestVerifyWebhook(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main"}`)
	secret := []byte("s3cret")
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if !VerifyWebhook(secret, sig, body) {
		t.Fatal("valid signature rejected")
	}
	if VerifyWebhook(secret, sig, []byte(`{"ref":"refs/heads/evil"}`)) {
		t.Fatal("tampered body accepted")
	}
	if VerifyWebhook(nil, sig, body) {
		t.Fatal("missing secret accepted")
	}
}

func TestInstallationsAndTokens(t *testing.T) {
	var sawJWT, sawToken bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/app/installations":
			sawJWT = strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ey")
			_, _ = w.Write([]byte(`[{"id":7,"account":{"login":"octo"}}]`))
		case r.URL.Path == "/app/installations/7/access_tokens":
			sawToken = r.Method == http.MethodPost
			_, _ = w.Write([]byte(`{"token":"ghs_inst","expires_at":"` + time.Now().Add(time.Hour).UTC().Format(time.RFC3339) + `"}`))
		case r.URL.Path == "/installation/repositories":
			if r.Header.Get("Authorization") != "Bearer ghs_inst" {
				t.Errorf("repositories must use the installation token, got %q", r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"repositories":[{"full_name":"octo/app","private":true,"default_branch":"main"}]}`))
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	app := New("1", testKey(t), "", "slipway-test")
	app.baseURL = srv.URL

	ins, err := app.InstallationsWithRepos(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !sawJWT || !sawToken {
		t.Fatalf("expected JWT-authenticated installation listing and a token exchange")
	}
	if len(ins) != 1 || ins[0].Account != "octo" || len(ins[0].Repos) != 1 || ins[0].Repos[0].FullName != "octo/app" || !ins[0].Repos[0].Private {
		t.Fatalf("installations = %+v", ins)
	}
	if token, err := app.TokenForRepo(context.Background(), "octo/app"); err != nil || token != "ghs_inst" {
		t.Fatalf("TokenForRepo = %q, %v", token, err)
	}
	if token, err := app.TokenForRepo(context.Background(), "octo/other"); err != nil || token != "" {
		t.Fatalf("TokenForRepo for unknown repo = %q, %v", token, err)
	}
	if u := CloneURL("octo/app", "ghs_inst"); !strings.HasPrefix(u, "https://x-access-token:ghs_inst@github.com/octo/app.git") {
		t.Fatalf("CloneURL = %s", u)
	}
}
