package costfluent

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"testing"
	"time"
)

// webhookVectors is testdata/webhook-vectors.json, which the Python and TypeScript clients and
// the n8n trigger verify too. A case's secret is SecretPrefix and Secret joined, as the file never
// holds a whole whsec_ secret (its _comment says why).
type webhookVectors struct {
	ToleranceSeconds int `json:"toleranceSeconds"`
	Cases            []struct {
		Name         string            `json:"name"`
		SecretPrefix string            `json:"secretPrefix"`
		Secret       string            `json:"secret"`
		Body         string            `json:"body"`
		Headers      map[string]string `json:"headers"`
		Now          int64             `json:"now"`
		Valid        bool              `json:"valid"`
		Error        string            `json:"error"`
	} `json:"cases"`
}

func readWebhookVectors(t *testing.T) webhookVectors {
	t.Helper()
	raw, err := os.ReadFile("testdata/webhook-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors webhookVectors
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	for i := range vectors.Cases {
		vectors.Cases[i].Secret = vectors.Cases[i].SecretPrefix + vectors.Cases[i].Secret
	}
	return vectors
}

func TestVerifyWebhook_SharedVectors_AcceptOrRefuseEachAsStated(t *testing.T) {
	vectors := readWebhookVectors(t)
	if time.Duration(vectors.ToleranceSeconds)*time.Second != WebhookTolerance {
		t.Fatalf("the vectors assume a %ds tolerance, WebhookTolerance is %s", vectors.ToleranceSeconds, WebhookTolerance)
	}
	for _, c := range vectors.Cases {
		t.Run(c.Name, func(t *testing.T) {
			header := http.Header{}
			for name, value := range c.Headers {
				header.Set(name, value)
			}
			event, err := VerifyWebhookAt([]byte(c.Body), header, c.Secret, time.Unix(c.Now, 0))
			if c.Valid {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				if event == nil {
					t.Fatal("no event returned")
				}
				return
			}
			var refused *WebhookVerificationError
			if !errors.As(err, &refused) {
				t.Fatalf("want %s, got %v", c.Error, err)
			}
			if refused.Code != c.Error {
				t.Fatalf("want %s, got %s (%v)", c.Error, refused.Code, err)
			}
		})
	}
}

func TestVerifyWebhook_ADelivery_ReturnsItsTypedEnvelope(t *testing.T) {
	for _, c := range readWebhookVectors(t).Cases {
		if c.Name != "a secret in the library form, keyed by its decoded bytes" {
			continue
		}
		header := http.Header{}
		for name, value := range c.Headers {
			header.Set(name, value)
		}
		event, err := VerifyWebhookAt([]byte(c.Body), header, c.Secret, time.Unix(c.Now, 0))
		if err != nil {
			t.Fatal(err)
		}
		var data struct {
			BudgetID string `json:"budget_id"`
		}
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatal(err)
		}
		if event.EventType != "budget_alert" || event.SchemaVersion != 1 || event.AppID == "" ||
			event.DeliveryID == nil || *event.DeliveryID != c.Headers["webhook-id"] ||
			event.OccurredAt.IsZero() || data.BudgetID != "bud_7Lm2Qx9Rt4Vw6Yz8Ab1Cd3" {
			t.Fatalf("envelope not read: %+v", event)
		}
		return
	}
	t.Fatal("the vector is missing")
}

func TestVerifyWebhook_ASignedBodyThatIsNoEvent_IsRefused(t *testing.T) {
	header := http.Header{}
	body := []byte("[]")
	secret := "s"
	header.Set(LegacySignatureHeader, legacyFor(body, secret))
	_, err := VerifyWebhookAt(body, header, secret, time.Now())
	var refused *WebhookVerificationError
	if !errors.As(err, &refused) || refused.Code != WebhookErrorInvalidBody {
		t.Fatalf("want invalid_body, got %v", err)
	}
}

func TestVerifyWebhook_AnEventWithLinks_ReturnsThem(t *testing.T) {
	header := http.Header{}
	body := []byte(`{"event_type":"budget_alert","test":true,"data":{},"links":{"console":"https://app.costfluent.com/budgets/bud_1","api":"https://api.costfluent.com/v1/budgets/bud_1"}}`)
	secret := "s"
	header.Set(LegacySignatureHeader, legacyFor(body, secret))
	event, err := VerifyWebhookAt(body, header, secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if event.Links.Console != "https://app.costfluent.com/budgets/bud_1" ||
		event.Links.API == nil || *event.Links.API != "https://api.costfluent.com/v1/budgets/bud_1" {
		t.Fatalf("links not read: %+v", event.Links)
	}
	if !event.Test {
		t.Fatal("a test send read as a delivery")
	}
}

func TestVerifyWebhook_AnEventDelivery_ReturnsItsEventID(t *testing.T) {
	header := http.Header{}
	body := []byte(`{"event_type":"budget_alert","delivery_id":"delivery-1","event_id":"evt_fioMX0Gdg0um4nHE2LMPlQ","data":{}}`)
	secret := "s"
	header.Set(LegacySignatureHeader, legacyFor(body, secret))
	event, err := VerifyWebhookAt(body, header, secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if event.EventID == nil || *event.EventID != "evt_fioMX0Gdg0um4nHE2LMPlQ" {
		t.Fatalf("event id not read: %v", event.EventID)
	}
}

func TestVerifyWebhook_ATestSend_HasANilEventID(t *testing.T) {
	header := http.Header{}
	body := []byte(`{"event_type":"channel_test","delivery_id":null,"event_id":null,"test":true,"data":{}}`)
	secret := "s"
	header.Set(LegacySignatureHeader, legacyFor(body, secret))
	event, err := VerifyWebhookAt(body, header, secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if event.EventID != nil {
		t.Fatalf("a test send names no event, got %q", *event.EventID)
	}
}

func TestVerifyWebhook_AnEventWhoseObjectNoRouteReads_HasANilAPILink(t *testing.T) {
	header := http.Header{}
	body := []byte(`{"event_type":"anomaly","data":{},"links":{"console":"https://app.costfluent.com/insights","api":null}}`)
	secret := "s"
	header.Set(LegacySignatureHeader, legacyFor(body, secret))
	event, err := VerifyWebhookAt(body, header, secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if event.Links.Console != "https://app.costfluent.com/insights" || event.Links.API != nil || event.Test {
		t.Fatalf("links not read: %+v", event.Links)
	}
}

func TestVerifyWebhook_TheClock_IsNowByDefault(t *testing.T) {
	header := http.Header{}
	header.Set(WebhookIDHeader, "msg")
	header.Set(WebhookTimestampHeader, "1")
	header.Set(WebhookSignatureHeader, "v1,AAAA")
	_, err := VerifyWebhook([]byte("{}"), header, "s")
	var refused *WebhookVerificationError
	if !errors.As(err, &refused) || refused.Code != WebhookErrorTimestampOutOfTolerance {
		t.Fatalf("a 1970 timestamp verified against the real clock: %v", err)
	}
}

func TestWebhookSigningKey_EachSecretForm_IsKeyedAsTheLibrariesKeyIt(t *testing.T) {
	cases := map[string]string{
		"whsec_dGVzdA==":   "test",
		"whsec_dGVzdA":     "whsec_dGVzdA",
		"whsec_dGVz-A==":   "whsec_dGVz-A==",
		"whsec_":           "whsec_",
		"whsec_dGVzdA==\n": "whsec_dGVzdA==\n",
		"free text":        "free text",
	}
	for secret, want := range cases {
		if got := string(WebhookSigningKey(secret)); got != want {
			t.Errorf("%q keyed %q, want %q", secret, got, want)
		}
	}
}

func legacyFor(body []byte, secret string) string {
	return legacySignaturePrefix + hex.EncodeToString(hmacSHA256([]byte(secret), body))
}

func hmacSHA256(key, message []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(message)
	return mac.Sum(nil)
}

func TestVerifyWebhook_AMalformedSignature_IsAMismatch(t *testing.T) {
	cases := map[string]http.Header{
		"a legacy signature of another algorithm": {LegacySignatureHeader: {"md5=00"}},
		"a legacy signature that is not hex":      {LegacySignatureHeader: {"sha256=zz"}},
		"a v1 entry that is not base64": {
			WebhookIDHeader:        {"msg"},
			WebhookTimestampHeader: {"100"},
			WebhookSignatureHeader: {"v1,!!!!"},
		},
	}
	for name, header := range cases {
		t.Run(name, func(t *testing.T) {
			canonical := http.Header{}
			for key, values := range header {
				canonical.Set(key, values[0])
			}
			_, err := VerifyWebhookAt([]byte("{}"), canonical, "s", time.Unix(100, 0))
			var refused *WebhookVerificationError
			if !errors.As(err, &refused) || refused.Code != WebhookErrorSignatureMismatch {
				t.Fatalf("want signature_mismatch, got %v", err)
			}
			if refused.Error() == "" {
				t.Fatal("no message")
			}
		})
	}
}
