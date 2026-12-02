package costfluent

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// WebhookTolerance is how far a delivery's webhook-timestamp may be from now, either way, before
// VerifyWebhook refuses it as a replay: the five minutes the Standard Webhooks libraries hold to.
const WebhookTolerance = 5 * time.Minute

// The headers a webhook delivery carries. Costfluent signs every delivery the Standard Webhooks
// way and, for receivers written before that, with the legacy signature too.
const (
	WebhookIDHeader        = "webhook-id"
	WebhookTimestampHeader = "webhook-timestamp"
	WebhookSignatureHeader = "webhook-signature"
	LegacySignatureHeader  = "X-Costfluent-Signature"
)

const (
	webhookSecretPrefix   = "whsec_"
	webhookSignatureV1    = "v1,"
	legacySignaturePrefix = "sha256="
)

// paddedBase64 is the form the Standard Webhooks libraries decode a secret from: standard base64
// with its padding. A secret in another form, an older Costfluent secret's URL-safe text or one a
// customer chose, is keyed by its own bytes, as Costfluent signs it.
var paddedBase64 = regexp.MustCompile(`^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$`)

// WebhookVerificationError says why VerifyWebhook refused a delivery. Code is one of the
// WebhookError* constants.
type WebhookVerificationError struct {
	Code    string
	Message string
}

func (e *WebhookVerificationError) Error() string { return "costfluent webhook: " + e.Message }

// Why VerifyWebhook refuses a delivery.
const (
	// WebhookErrorMissingSignature: the request carries neither signature header.
	WebhookErrorMissingSignature = "missing_signature"
	// WebhookErrorMissingHeader: webhook-signature came without webhook-id or webhook-timestamp.
	WebhookErrorMissingHeader = "missing_header"
	// WebhookErrorInvalidTimestamp: webhook-timestamp is not whole Unix seconds.
	WebhookErrorInvalidTimestamp = "invalid_timestamp"
	// WebhookErrorTimestampOutOfTolerance: webhook-timestamp is more than WebhookTolerance from now.
	WebhookErrorTimestampOutOfTolerance = "timestamp_out_of_tolerance"
	// WebhookErrorSignatureMismatch: no signature matches the secret, or the body was changed.
	WebhookErrorSignatureMismatch = "signature_mismatch"
	// WebhookErrorInvalidBody: the signature matched, but the body is not a JSON object.
	WebhookErrorInvalidBody = "invalid_body"
)

// WebhookEvent is the body of a webhook delivery. Data holds the event's own fields, which depend
// on EventType; decode it into the shape the webhooks page documents for that type.
type WebhookEvent struct {
	EventType     string    `json:"event_type"`
	SchemaVersion int       `json:"schema_version"`
	Subject       string    `json:"subject"`
	Content       string    `json:"content"`
	HTMLContent   string    `json:"html_content"`
	Timestamp     time.Time `json:"timestamp"`
	AppID         string    `json:"app_id"`
	DeliveryID    *string   `json:"delivery_id"`
	// EventID names the stored event, which every delivery of it carries; nil for a test send and
	// for a scheduled report, which is no event.
	EventID    *string   `json:"event_id"`
	OccurredAt time.Time `json:"occurred_at"`
	// Test is true for a test send, which no event caused, such as a channel test.
	Test  bool            `json:"-"`
	Data  json.RawMessage `json:"data"`
	Links WebhookLinks    `json:"links"`
}

// WebhookLinks says where a delivery's event opens: Console is its page in the Costfluent
// console, and API the Public API route that reads its object, nil where no route does.
type WebhookLinks struct {
	Console string  `json:"console"`
	API     *string `json:"api"`
}

// VerifyWebhook checks that a webhook delivery came from Costfluent and returns its body. Pass
// the request body exactly as received, before any JSON decoding, the request's headers, and the
// webhook's signing secret as Costfluent showed it. It checks every signature webhook-signature
// carries, so a delivery signed during a secret rotation verifies with either secret, and refuses
// one whose webhook-timestamp is more than WebhookTolerance from now. A delivery without that
// header is checked against the legacy X-Costfluent-Signature instead.
func VerifyWebhook(body []byte, header http.Header, secret string) (*WebhookEvent, error) {
	return VerifyWebhookAt(body, header, secret, time.Now())
}

// VerifyWebhookAt is VerifyWebhook as of now, for a receiver with its own clock.
func VerifyWebhookAt(body []byte, header http.Header, secret string, now time.Time) (*WebhookEvent, error) {
	if err := verifyWebhookSignature(body, header, secret, now); err != nil {
		return nil, err
	}
	var event WebhookEvent
	if err := json.Unmarshal(body, &event); err != nil {
		return nil, &WebhookVerificationError{WebhookErrorInvalidBody, fmt.Sprintf("the body is not a webhook event: %v", err)}
	}
	// Read apart from the rest, so a signed body whose test is no boolean, as the Standard Webhooks
	// specification's own vector has, still verifies; only a literal true marks a test.
	var marker struct {
		Test json.RawMessage `json:"test"`
	}
	if json.Unmarshal(body, &marker) == nil {
		event.Test = string(marker.Test) == "true"
	}
	return &event, nil
}

func verifyWebhookSignature(body []byte, header http.Header, secret string, now time.Time) error {
	signatures := header.Get(WebhookSignatureHeader)
	if signatures == "" {
		legacy := header.Get(LegacySignatureHeader)
		if legacy == "" {
			return &WebhookVerificationError{WebhookErrorMissingSignature, "the request carries no signature"}
		}
		return verifyLegacySignature(body, legacy, secret)
	}

	id, timestamp := header.Get(WebhookIDHeader), header.Get(WebhookTimestampHeader)
	if id == "" || timestamp == "" {
		return &WebhookVerificationError{WebhookErrorMissingHeader, "webhook-signature came without webhook-id or webhook-timestamp"}
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return &WebhookVerificationError{WebhookErrorInvalidTimestamp, "webhook-timestamp is not whole Unix seconds"}
	}
	if offset := now.Sub(time.Unix(seconds, 0)); offset > WebhookTolerance || offset < -WebhookTolerance {
		return &WebhookVerificationError{WebhookErrorTimestampOutOfTolerance, "webhook-timestamp is too far from now"}
	}

	mac := hmac.New(sha256.New, WebhookSigningKey(secret))
	mac.Write([]byte(id + "." + timestamp + "."))
	mac.Write(body)
	expected := mac.Sum(nil)
	for entry := range strings.FieldsSeq(signatures) {
		encoded, ok := strings.CutPrefix(entry, webhookSignatureV1)
		if !ok {
			continue
		}
		actual, err := base64.StdEncoding.DecodeString(encoded)
		if err == nil && subtle.ConstantTimeCompare(actual, expected) == 1 {
			return nil
		}
	}
	return &WebhookVerificationError{WebhookErrorSignatureMismatch, "no signature matches the secret"}
}

func verifyLegacySignature(body []byte, signature, secret string) error {
	encoded, ok := strings.CutPrefix(strings.TrimSpace(signature), legacySignaturePrefix)
	actual, err := hex.DecodeString(encoded)
	if !ok || err != nil {
		return &WebhookVerificationError{WebhookErrorSignatureMismatch, "X-Costfluent-Signature is not sha256=<hex>"}
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	if subtle.ConstantTimeCompare(actual, mac.Sum(nil)) != 1 {
		return &WebhookVerificationError{WebhookErrorSignatureMismatch, "X-Costfluent-Signature does not match the secret"}
	}
	return nil
}

// WebhookSigningKey is the key webhook-signature is signed with for secret: the decoded bytes
// when the secret is whsec_ followed by padded standard base64, the form a Standard Webhooks
// library takes as given, and the secret's own bytes otherwise. Pass it to a library's raw-key
// mode to verify a secret in another form there.
func WebhookSigningKey(secret string) []byte {
	if encoded, ok := strings.CutPrefix(secret, webhookSecretPrefix); ok && encoded != "" && paddedBase64.MatchString(encoded) {
		if decoded, err := base64.StdEncoding.DecodeString(encoded); err == nil && len(decoded) > 0 {
			return decoded
		}
	}
	return []byte(secret)
}
