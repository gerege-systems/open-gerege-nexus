package eidrp

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// The SDK's golden vectors (eid-mongolia-sdk test/fixtures/devicelink_golden.json),
// which the iOS, Android and TypeScript SDKs read as they are.
func TestDeviceLinkGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/devicelink_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Vectors []struct {
			Name  string `json:"name"`
			Input struct {
				DeviceLinkBase, SessionSecret, DeviceLinkType, SessionToken, SessionType, Lang string
				RPChallengeOrDigest                                                            string `json:"rpChallengeOrDigest"`
				RelyingPartyName, BrokeredRpName, Interactions, InitialCallbackUrl             string
				ElapsedSeconds                                                                 *int64 `json:"elapsedSeconds"`
			} `json:"input"`
			DeviceLink string `json:"deviceLink"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Vectors) < 10 {
		t.Fatalf("only %d vectors", len(file.Vectors))
	}
	for _, v := range file.Vectors {
		in := v.Input
		d := DeviceLink{
			Base: in.DeviceLinkBase, SessionToken: in.SessionToken, SessionSecret: in.SessionSecret,
			SessionType: in.SessionType, Challenge: in.RPChallengeOrDigest, RPName: in.RelyingPartyName,
			BrokeredRP: in.BrokeredRpName, Interactions: in.Interactions, CallbackURL: in.InitialCallbackUrl,
		}
		elapsed := int64(-1)
		if in.ElapsedSeconds != nil {
			elapsed = *in.ElapsedSeconds
		}
		got, err := d.build(in.DeviceLinkType, in.Lang, time.Time{}, elapsed)
		if err != nil || got != v.DeviceLink {
			t.Errorf("%s:\n got  %s (%v)\n want %s", v.Name, got, err, v.DeviceLink)
		}
	}
}

func TestDeviceLinkQRElapsed(t *testing.T) {
	start := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	d := DeviceLink{
		Base: "https://ca.eidmongolia.mn/dl", SessionToken: "tok_EN-1", SessionSecret: "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=",
		SessionType: "auth", Challenge: "Y2hhbGxlbmdl", RPName: "TransX", Interactions: "W10=", ReceivedAt: start,
	}
	at7, err := d.URL(LinkQR, "mon", start.Add(7900*time.Millisecond))
	if err != nil || !strings.Contains(at7, "?deviceLinkType=QR&elapsedSeconds=7&sessionToken=tok_EN-1&sessionType=auth&version=1.0&lang=mon&authCode=") {
		t.Fatalf("QR at 7.9 s: %s %v", at7, err)
	}
	if back, _ := d.URL(LinkQR, "mon", start.Add(-time.Second)); !strings.Contains(back, "elapsedSeconds=0&") {
		t.Fatalf("a clock stepped back: %s", back)
	}
	if at8, _ := d.URL(LinkQR, "mon", start.Add(8*time.Second)); at8 == at7 {
		t.Fatal("the authCode did not change with the second")
	}
	if _, err := d.URL(LinkWeb2App, "mon", start); err == nil {
		t.Fatal("a Web2App link without a callback")
	}
	d.SessionSecret = "not base64!"
	if _, err := d.URL(LinkQR, "mon", start); err == nil {
		t.Fatal("a malformed secret")
	}
}
