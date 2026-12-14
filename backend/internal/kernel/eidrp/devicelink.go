package eidrp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Device link v3 — the link a phone opens or a QR code carries
// (developer.eidmongolia.mn/en/api-auth-device-link; the SDK's
// src/devicelinkv3.ts and test/fixtures/devicelink_golden.json):
//
//	QR:      {base}?deviceLinkType=QR&elapsedSeconds={E}&sessionToken={T}&sessionType={S}&version=1.0&lang={L}&authCode={A}
//	Web2App: {base}?deviceLinkType=Web2App&sessionToken={T}&sessionType={S}&version=1.0&lang={L}&authCode={A}
//
// authCode = BASE64URL-NOPAD(HMAC-SHA256(BASE64-DECODE(sessionSecret), payload)),
// payload = "smart-id" | protocol | challenge | B64(rpName) | B64(brokeredRpName)
// | interactions | initialCallbackUrl (not for QR) | the link without authCode.
//
// The session secret is what proves a link came from this relying party, so
// the link is built here, on the server, and the secret never reaches a
// browser. A QR link carries the seconds since the session started and goes
// stale after about twenty: the page asks for a fresh one every second.

// Device link types.
const (
	LinkQR      = "QR"
	LinkWeb2App = "Web2App"
	LinkApp2App = "App2App"
)

// DeviceLink is what a device-link session needs kept to build its links: the
// session's token and secret from eID's answer, and exactly the values sent.
type DeviceLink struct {
	Base          string    // deviceLinkBase, e.g. https://ca.eidmongolia.mn/dl
	SessionToken  string    // sessionToken, as sent
	SessionSecret string    // sessionSecret, standard base64 — server only
	SessionType   string    // auth | sign | cert
	Challenge     string    // auth: rpChallenge; sign: digest (base64 text); cert: ""
	RPName        string    // relyingPartyName as sent
	BrokeredRP    string    // always "" for eID
	Interactions  string    // the base64 interactions string as sent; cert: ""
	CallbackURL   string    // initialCallbackUrl as sent; required for Web2App/App2App
	ReceivedAt    time.Time // when this server received the start answer
}

var (
	linkTokenRE = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	linkLangRE  = regexp.MustCompile(`^[a-z]{3}$`)
	linkProto   = map[string]string{"auth": "ACSP_V2", "sign": "RAW_DIGEST_SIGNATURE", "cert": ""}
)

// URL builds the link of the given type. lang is ISO 639-2 (mon, eng); now is
// the moment it is shown, which only a QR link carries.
func (d DeviceLink) URL(linkType, lang string, now time.Time) (string, error) {
	return d.build(linkType, lang, now, -1)
}

func (d DeviceLink) build(linkType, lang string, now time.Time, elapsedOverride int64) (string, error) {
	base := strings.TrimSpace(d.Base)
	u, err := url.Parse(base)
	if base == "" || err != nil || u.Scheme != "https" || u.Host == "" || strings.ContainsAny(base, "?#") {
		return "", errors.New("eid device link: the base is not an https URL without query")
	}
	if linkType != LinkQR && linkType != LinkWeb2App && linkType != LinkApp2App {
		return "", fmt.Errorf("eid device link: type %q", linkType)
	}
	proto, ok := linkProto[d.SessionType]
	if !ok {
		return "", fmt.Errorf("eid device link: session type %q", d.SessionType)
	}
	if !linkTokenRE.MatchString(d.SessionToken) {
		return "", errors.New("eid device link: malformed session token")
	}
	if !linkLangRE.MatchString(lang) {
		return "", errors.New("eid device link: lang is three lower-case letters")
	}
	secret, err := base64.StdEncoding.DecodeString(d.SessionSecret)
	if err != nil || len(secret) == 0 {
		return "", errors.New("eid device link: the session secret is not standard base64")
	}
	if d.SessionType != "cert" && d.Challenge == "" {
		return "", errors.New("eid device link: the challenge is missing")
	}

	qr := linkType == LinkQR
	callback := ""
	if !qr {
		if callback = d.CallbackURL; callback == "" {
			return "", fmt.Errorf("eid device link: a %s link needs a session started with a callback", linkType)
		}
	}
	elapsed := ""
	if qr {
		e := elapsedOverride
		if e < 0 {
			if d.ReceivedAt.IsZero() {
				return "", errors.New("eid device link: a QR link needs the moment the session started")
			}
			// A clock stepped back must not give a negative count: eID refuses
			// an elapsed time from the future.
			e = max(0, int64(now.Sub(d.ReceivedAt)/time.Second))
		}
		elapsed = fmt.Sprintf("&elapsedSeconds=%d", e)
	}

	unprotected := base + "?deviceLinkType=" + linkType + elapsed + "&sessionToken=" + d.SessionToken +
		"&sessionType=" + d.SessionType + "&version=1.0&lang=" + lang
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	payload := strings.Join([]string{
		"smart-id", proto, d.Challenge, b64(d.RPName), b64(d.BrokeredRP), d.Interactions, callback, unprotected,
	}, "|")
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(payload))
	return unprotected + "&authCode=" + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}
