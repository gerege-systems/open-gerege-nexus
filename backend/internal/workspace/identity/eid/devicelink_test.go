package eid

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Against an eID that answers the RP-API v3 way, a device-link start sends the
// documented body, keeps the session's secret on the server and hands the page
// signed QR links — never the bare session id, which the v3 app refuses.
func TestDeviceLinkStartGivesSignedQRLinks(t *testing.T) {
	var sent map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/authentication/device-link/anonymous" || r.Header.Get("Authorization") != "Bearer rp_sk_test" {
			http.Error(w, "unexpected", http.StatusTeapot)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		_, _ = w.Write([]byte(`{"sessionID":"9f0c6b7e-0000-4000-8000-000000000001","sessionToken":"tok_abcdefghijklmnopqrstuvwxyz0123","sessionSecret":"AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=","deviceLinkBase":"https://ca.eidmongolia.mn/dl","vc":"48213","expiresAt":"2099-01-01T00:00:00Z"}`))
	}))
	defer server.Close()
	t.Setenv("EID_MOCK_MODE", "false")
	t.Setenv("EID_BASE_URL", server.URL)
	t.Setenv("EID_RP_UUID", "00000000-0000-4000-8000-000000000000")
	t.Setenv("EID_RP_SECRET", "rp_sk_test")
	t.Setenv("EID_RP_NAME", "TransX")
	svc := NewEIDService()

	started, err := svc.StartDeviceLink(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	params, _ := sent["signatureProtocolParameters"].(map[string]any)
	ia, _ := sent["interactions"].(string)
	decoded, _ := base64.StdEncoding.DecodeString(ia)
	if params["rpChallenge"] == "" || !strings.Contains(string(decoded), "displayTextAndPIN") || sent["rpChallenge"] != nil {
		t.Fatalf("not the v3 body: %v", sent)
	}
	if len(started.QRLinks) != qrRun || started.VerificationCode != "48213" || started.DeviceLinkBase != "" {
		t.Fatalf("start: %+v", started)
	}
	first := started.QRLinks[0]
	if !strings.HasPrefix(first, "https://ca.eidmongolia.mn/dl?deviceLinkType=QR&elapsedSeconds=0&sessionToken=tok_abcdefghijklmnopqrstuvwxyz0123&sessionType=auth&version=1.0&lang=mon&authCode=") ||
		started.DeviceLinkURL != first || strings.Contains(first, "sessionSecret") || strings.Contains(first, "AAECAwQF") {
		t.Fatalf("first QR link: %s", first)
	}
	if !strings.Contains(started.QRLinks[5], "elapsedSeconds=5&") {
		t.Fatalf("sixth link: %s", started.QRLinks[5])
	}

	again, err := svc.QRLinks(started.SessionID)
	if err != nil || len(again.QRLinks) != qrRun {
		t.Fatalf("next run: %v %v", again, err)
	}
	if _, err := svc.QRLinks("someone-elses"); err == nil {
		t.Fatal("links for a session this server did not start")
	}
}
