package resources

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
)

func pending() error {
	return &costfluent.APIError{StatusCode: 400, Errors: []costfluent.FieldError{
		{Name: "credentials", Reason: "not shared yet", Code: costfluent.CodeGcpAccessPending},
	}}
}

func TestCreateProviderRetriesGcpAccessPendingUntilItConnects(t *testing.T) {
	t.Parallel()
	calls := 0
	created, err := retryingAccessPending(context.Background(), func() (*costfluent.ProviderCreated, error) {
		calls++
		if calls < 3 {
			return nil, pending()
		}
		return &costfluent.ProviderCreated{ID: "prv_1"}, nil
	}, time.Millisecond, time.Second)

	if err != nil || created.ID != "prv_1" || calls != 3 {
		t.Fatalf("created %+v, err %v, calls %d", created, err, calls)
	}
}

func TestCreateProviderRetriesAwsAccessPendingUntilItConnects(t *testing.T) {
	t.Parallel()
	calls := 0
	created, err := retryingAccessPending(context.Background(), func() (*costfluent.ProviderCreated, error) {
		calls++
		if calls < 2 {
			return nil, &costfluent.APIError{StatusCode: 400, Errors: []costfluent.FieldError{
				{Name: "credentials", Reason: "role not assumable yet", Code: costfluent.CodeAwsAccessPending},
			}}
		}
		return &costfluent.ProviderCreated{ID: "prv_aws"}, nil
	}, time.Millisecond, time.Second)

	if err != nil || created.ID != "prv_aws" || calls != 2 {
		t.Fatalf("created %+v, err %v, calls %d", created, err, calls)
	}
}

func TestCreateProviderDoesNotRetryOtherFailures(t *testing.T) {
	t.Parallel()
	calls := 0
	_, err := retryingAccessPending(context.Background(), func() (*costfluent.ProviderCreated, error) {
		calls++
		return nil, &costfluent.APIError{StatusCode: 400, Detail: "invalid billing account"}
	}, time.Millisecond, time.Second)

	if err == nil || calls != 1 {
		t.Fatalf("err %v, calls %d", err, calls)
	}
}

func TestCreateProviderGivesUpAtTheDeadline(t *testing.T) {
	t.Parallel()
	calls := 0
	_, err := retryingAccessPending(context.Background(), func() (*costfluent.ProviderCreated, error) {
		calls++
		return nil, pending()
	}, 10*time.Millisecond, 35*time.Millisecond)

	if !costfluent.HasCode(err, costfluent.CodeGcpAccessPending) || calls < 2 || calls > 4 {
		t.Fatalf("err %v, calls %d", err, calls)
	}
}

func TestUpdateProviderRetriesAwsAccessPendingUntilItIsStored(t *testing.T) {
	t.Parallel()
	calls := 0
	updated, err := retryingAccessPending(context.Background(), func() (*costfluent.Provider, error) {
		calls++
		if calls < 2 {
			return nil, &costfluent.APIError{StatusCode: 400, Errors: []costfluent.FieldError{
				{Name: "credentials", Reason: "role not assumable yet", Code: costfluent.CodeAwsAccessPending},
			}}
		}
		return &costfluent.Provider{ID: "prv_aws"}, nil
	}, time.Millisecond, time.Second)

	if err != nil || updated.ID != "prv_aws" || calls != 2 {
		t.Fatalf("updated %+v, err %v, calls %d", updated, err, calls)
	}
}

func TestCreateProviderStopsWhenCancelled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := retryingAccessPending(ctx, func() (*costfluent.ProviderCreated, error) {
		return nil, pending()
	}, time.Hour, 3*time.Hour)

	var apiErr *costfluent.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err %v", err)
	}
}

// The schema default must match the server's, or an apply that omits the attribute plans a change
// on every run.
func TestProviderSyncFrequencyDefaultsToOnceADay(t *testing.T) {
	t.Parallel()
	var resp resource.SchemaResponse
	(&ProviderResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)

	attribute := resp.Schema.Attributes["sync_frequency_minutes"].(schema.Int64Attribute)
	var value defaults.Int64Response
	attribute.Default.DefaultInt64(context.Background(), defaults.Int64Request{}, &value)

	if got := value.PlanValue.ValueInt64(); got != 1440 {
		t.Fatalf("sync_frequency_minutes defaults to %d, want 1440", got)
	}
}

// An apply that omits enable_automatic_syncing keeps the server's default, on, without planning a
// change on every run.
func TestProviderAutomaticSyncingDefaultsToOn(t *testing.T) {
	t.Parallel()
	var resp resource.SchemaResponse
	(&ProviderResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)

	attribute := resp.Schema.Attributes["enable_automatic_syncing"].(schema.BoolAttribute)
	if !attribute.Optional || !attribute.Computed {
		t.Fatalf("enable_automatic_syncing optional %v computed %v, want both", attribute.Optional, attribute.Computed)
	}
	var value defaults.BoolResponse
	attribute.Default.DefaultBool(context.Background(), defaults.BoolRequest{}, &value)

	if !value.PlanValue.ValueBool() {
		t.Fatal("enable_automatic_syncing defaults to false, want true")
	}
}

// An apply that omits hourly_cost keeps the server's default, off, without planning a change on
// every run.
func TestProviderHourlyCostDefaultsToOff(t *testing.T) {
	t.Parallel()
	var resp resource.SchemaResponse
	(&ProviderResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)

	attribute := resp.Schema.Attributes["hourly_cost"].(schema.BoolAttribute)
	if !attribute.Optional || !attribute.Computed {
		t.Fatalf("hourly_cost optional %v computed %v, want both", attribute.Optional, attribute.Computed)
	}
	var value defaults.BoolResponse
	attribute.Default.DefaultBool(context.Background(), defaults.BoolRequest{}, &value)

	if value.PlanValue.ValueBool() {
		t.Fatal("hourly_cost defaults to true, want false")
	}
}
