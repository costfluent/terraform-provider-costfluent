package costfluent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// contractOps is the operation each exported client method starts with. A method that creates and
// then reads, or walks pages, may send more requests; each of those must be a spec operation too.
var contractOps = map[string]struct{ Method, Path string }{
	"ListAllocationLookups":          {"GET", "/v1/allocation/lookups"},
	"ListAllocationLookupsPage":      {"GET", "/v1/allocation/lookups"},
	"GetAllocationLookup":            {"GET", "/v1/allocation/lookups/{lookupId}"},
	"CreateAllocationLookup":         {"POST", "/v1/allocation/lookups"},
	"UpdateAllocationLookup":         {"PUT", "/v1/allocation/lookups/{lookupId}"},
	"ReplaceAllocationLookupEntries": {"PUT", "/v1/allocation/lookups/{lookupId}/entries"},
	"DeleteAllocationLookup":         {"DELETE", "/v1/allocation/lookups/{lookupId}"},
	"ListAllocationRules":            {"GET", "/v1/allocation/rules"},
	"ListAllocationRulesPage":        {"GET", "/v1/allocation/rules"},
	"CreateAllocationRule":           {"POST", "/v1/allocation/rules"},
	"PreviewAllocationRule":          {"POST", "/v1/allocation/rules/preview"},
	"TraceCostLine":                  {"POST", "/v1/allocation/trace"},
	"UpdateAllocationRule":           {"PUT", "/v1/allocation/rules/{ruleId}"},
	"ReorderAllocationRules":         {"POST", "/v1/allocation/rules/order"},
	"DeleteAllocationRule":           {"DELETE", "/v1/allocation/rules/{ruleId}"},
	"GetAllocationCoverage":          {"GET", "/v1/allocation/coverage"},

	"ListAnnotations":    {"GET", "/v1/annotations"},
	"ListAllAnnotations": {"GET", "/v1/annotations"},
	"GetAnnotation":      {"GET", "/v1/annotations/{annotationId}"},
	"CreateAnnotation":   {"POST", "/v1/annotations"},
	"UpdateAnnotation":   {"PUT", "/v1/annotations/{annotationId}"},
	"ResolveAnnotation":  {"POST", "/v1/annotations/{annotationId}/resolve"},
	"ReopenAnnotation":   {"POST", "/v1/annotations/{annotationId}/reopen"},
	"DeleteAnnotation":   {"DELETE", "/v1/annotations/{annotationId}"},
	"ListChangeEvents":   {"GET", "/v1/change-events"},

	"ListAnomalies":      {"GET", "/v1/anomalies"},
	"AcknowledgeAnomaly": {"POST", "/v1/anomalies/{anomalyId}/acknowledge"},

	"ListCommitments":       {"GET", "/v1/commitments"},
	"ListAllCommitments":    {"GET", "/v1/commitments"},
	"GetCommitmentCoverage": {"GET", "/v1/commitments/coverage"},

	"GetKubernetesEfficiency": {"GET", "/v1/kubernetes/efficiency"},

	"ListSavingsItems":       {"GET", "/v1/savings-items"},
	"ListAllSavingsItems":    {"GET", "/v1/savings-items"},
	"GetSavingsItem":         {"GET", "/v1/savings-items/{savingsItemId}"},
	"AcceptSavingsItem":      {"POST", "/v1/savings-items/{savingsItemId}/accept"},
	"ImplementSavingsItem":   {"POST", "/v1/savings-items/{savingsItemId}/implement"},
	"RejectSavingsItem":      {"POST", "/v1/savings-items/{savingsItemId}/reject"},
	"AssignSavingsItemOwner": {"PUT", "/v1/savings-items/{savingsItemId}/owner"},

	"ListSavingsViews":    {"GET", "/v1/savings-views"},
	"ListAllSavingsViews": {"GET", "/v1/savings-views"},
	"GetSavingsView":      {"GET", "/v1/savings-views/{savingsViewId}"},
	"CreateSavingsView":   {"POST", "/v1/savings-views"},
	"UpdateSavingsView":   {"PUT", "/v1/savings-views/{savingsViewId}"},
	"DeleteSavingsView":   {"DELETE", "/v1/savings-views/{savingsViewId}"},

	"GetEntitlement": {"GET", "/v1/entitlement"},
	"GetUsage":       {"GET", "/v1/usage"},

	"GetMe": {"GET", "/v1/me"},

	"ListAuditLogs":    {"GET", "/v1/audit-logs"},
	"ListAllAuditLogs": {"GET", "/v1/audit-logs"},
	"ListEvents":       {"GET", "/v1/events"},
	"ListAllEvents":    {"GET", "/v1/events"},
	"GetEvent":         {"GET", "/v1/events/{eventId}"},

	"ListBusinessMetrics":        {"GET", "/v1/business-metrics"},
	"ListAllBusinessMetrics":     {"GET", "/v1/business-metrics"},
	"GetBusinessMetric":          {"GET", "/v1/business-metrics/{metricId}"},
	"CreateBusinessMetric":       {"POST", "/v1/business-metrics"},
	"UpdateBusinessMetric":       {"PUT", "/v1/business-metrics/{metricId}"},
	"DeleteBusinessMetric":       {"DELETE", "/v1/business-metrics/{metricId}"},
	"ImportBusinessMetricValues": {"POST", "/v1/business-metrics/{metricId}/values"},
	"ListBusinessMetricValues":   {"GET", "/v1/business-metrics/{metricId}/values"},

	"ListBudgets":           {"GET", "/v1/budgets"},
	"ListAllBudgets":        {"GET", "/v1/budgets"},
	"GetBudget":             {"GET", "/v1/budgets/{budgetId}"},
	"CreateBudget":          {"POST", "/v1/budgets"},
	"UpdateBudget":          {"PUT", "/v1/budgets/{budgetId}"},
	"DeleteBudget":          {"DELETE", "/v1/budgets/{budgetId}"},
	"GetBudgetGrid":         {"GET", "/v1/budgets/{budgetId}/grid"},
	"SaveBudgetVersion":     {"POST", "/v1/budgets/{budgetId}/versions"},
	"ActivateBudgetVersion": {"POST", "/v1/budgets/{budgetId}/versions/{versionId}/activate"},
	"DeleteBudgetVersion":   {"DELETE", "/v1/budgets/{budgetId}/versions/{versionId}"},

	"ListCostAlerts":             {"GET", "/v1/cost-alerts"},
	"ListArchivedCostAlerts":     {"GET", "/v1/cost-alerts"},
	"ListAllArchivedCostAlerts":  {"GET", "/v1/cost-alerts"},
	"ListAllCostAlerts":          {"GET", "/v1/cost-alerts"},
	"GetCostAlert":               {"GET", "/v1/cost-alerts/{alertId}"},
	"CreateCostAlert":            {"POST", "/v1/cost-alerts"},
	"PreviewCostAlert":           {"POST", "/v1/cost-alerts/preview"},
	"UpdateCostAlert":            {"PUT", "/v1/cost-alerts/{alertId}"},
	"DeleteCostAlert":            {"DELETE", "/v1/cost-alerts/{alertId}"},
	"MarkCostAlertEventExpected": {"POST", "/v1/cost-alerts/{alertId}/events/{eventId}/mark-expected"},
	"PauseCostAlert":             {"POST", "/v1/cost-alerts/{alertId}/pause"},
	"ResumeCostAlert":            {"POST", "/v1/cost-alerts/{alertId}/resume"},
	"ArchiveCostAlert":           {"POST", "/v1/cost-alerts/{alertId}/archive"},
	"RestoreCostAlert":           {"POST", "/v1/cost-alerts/{alertId}/restore"},
	"DuplicateCostAlert":         {"POST", "/v1/cost-alerts/{alertId}/duplicate"},
	"SendCostAlertTest":          {"POST", "/v1/cost-alerts/{alertId}/test"},
	"BulkUpdateCostAlerts":       {"POST", "/v1/cost-alerts/bulk"},

	"ListCostAlertEvents": {"GET", "/v1/cost-alerts/{alertId}/events"},

	"QueryCostData":       {"GET", "/v1/costs"},
	"GetCostSummary":      {"GET", "/v1/costs/summary"},
	"GetCostForecast":     {"GET", "/v1/costs/forecast"},
	"ListDimensionValues": {"GET", "/v1/costs/dimensions"},
	"GetCostChange":       {"GET", "/v1/costs/change"},
	"ListCostMovers":      {"GET", "/v1/costs/change/movers"},
	"GetCostChangeTree":   {"GET", "/v1/costs/change-tree"},

	"ListCostReports":                  {"GET", "/v1/cost-reports"},
	"ListCostReportsPage":              {"GET", "/v1/cost-reports"},
	"GetCostReport":                    {"GET", "/v1/cost-reports/{costReportId}"},
	"GetCostReportData":                {"GET", "/v1/cost-reports/{costReportId}/data"},
	"GetCostReportDataWithOptions":     {"GET", "/v1/cost-reports/{costReportId}/data"},
	"GetCostReportSQL":                 {"GET", "/v1/cost-reports/{costReportId}/sql"},
	"ListCostReportMonthSnapshots":     {"GET", "/v1/cost-reports/{costReportId}/month-snapshots"},
	"ListCostReportMonthSnapshotsPage": {"GET", "/v1/cost-reports/{costReportId}/month-snapshots"},
	"GetCostReportMonthSnapshot":       {"GET", "/v1/cost-reports/{costReportId}/month-snapshots/{month}"},
	"CreateCostReport":                 {"POST", "/v1/cost-reports"},
	"UpdateCostReport":                 {"PUT", "/v1/cost-reports/{costReportId}"},
	"DeleteCostReport":                 {"DELETE", "/v1/cost-reports/{costReportId}"},
	"PreviewCostReport":                {"POST", "/v1/cost-reports/preview"},

	"ListDashboards":    {"GET", "/v1/dashboards"},
	"ListAllDashboards": {"GET", "/v1/dashboards"},
	"GetDashboard":      {"GET", "/v1/dashboards/{dashboardId}"},
	"CreateDashboard":   {"POST", "/v1/dashboards"},
	"UpdateDashboard":   {"PUT", "/v1/dashboards/{dashboardId}"},
	"DeleteDashboard":   {"DELETE", "/v1/dashboards/{dashboardId}"},

	"GetDashboardAccess":  {"GET", "/v1/dashboards/{dashboardId}/access"},
	"SetDashboardAccess":  {"PUT", "/v1/dashboards/{dashboardId}/access"},
	"GetCostReportAccess": {"GET", "/v1/cost-reports/{costReportId}/access"},
	"SetCostReportAccess": {"PUT", "/v1/cost-reports/{costReportId}/access"},
	"GetCostAlertAccess":  {"GET", "/v1/cost-alerts/{alertId}/access"},
	"SetCostAlertAccess":  {"PUT", "/v1/cost-alerts/{alertId}/access"},

	"SetDashboardSavedFilter": {"PUT", "/v1/dashboards/{dashboardId}/saved-filter"},
	"SetDashboardDefault":     {"PUT", "/v1/dashboards/{dashboardId}/default"},
	"ListDashboardVersions":   {"GET", "/v1/dashboards/{dashboardId}/versions"},
	"RestoreDashboardVersion": {"POST", "/v1/dashboards/{dashboardId}/versions/{versionId}/restore"},
	"GetDashboardWidget":      {"GET", "/v1/dashboards/{dashboardId}/widgets/{widgetId}"},
	"GetDashboardWidgetData":  {"GET", "/v1/dashboards/{dashboardId}/widgets/{widgetId}/data"},
	"CreateDashboardWidget":   {"POST", "/v1/dashboards/{dashboardId}/widgets"},
	"UpdateDashboardWidget":   {"PUT", "/v1/dashboards/{dashboardId}/widgets/{widgetId}"},
	"DeleteDashboardWidget":   {"DELETE", "/v1/dashboards/{dashboardId}/widgets/{widgetId}"},

	"ListExchangeRates": {"GET", "/v1/exchange-rates"},

	"ListFolders":          {"GET", "/v1/folders"},
	"GetFolder":            {"GET", "/v1/folders/{folderId}"},
	"CreateFolder":         {"POST", "/v1/folders"},
	"UpdateFolder":         {"PUT", "/v1/folders/{folderId}"},
	"SetFolderSavedFilter": {"PUT", "/v1/folders/{folderId}/saved-filter"},
	"DeleteFolder":         {"DELETE", "/v1/folders/{folderId}"},

	"ListProviders":               {"GET", "/v1/providers"},
	"ListAllProviders":            {"GET", "/v1/providers"},
	"GetProvider":                 {"GET", "/v1/providers/{providerId}"},
	"ListCollectionStatus":        {"GET", "/v1/providers/collection-status"},
	"ListAllCollectionStatus":     {"GET", "/v1/providers/collection-status"},
	"GetProviderCollectionStatus": {"GET", "/v1/providers/{providerId}/collection-status"},
	"CreateProvider":              {"POST", "/v1/providers"},
	"UpdateProvider":              {"PUT", "/v1/providers/{providerId}"},
	"DeleteProvider":              {"DELETE", "/v1/providers/{providerId}"},
	"TestProviderConnection":      {"POST", "/v1/providers/{providerId}/test"},
	"TriggerProviderSync":         {"POST", "/v1/providers/{providerId}/sync"},
	"ProvisionGcpServiceAccount":  {"POST", "/v1/providers/gcp/service-account"},
	"ProvisionAzureFederation":    {"POST", "/v1/providers/azure/federation"},
	"GetAwsConnector":             {"GET", "/v1/providers/aws/connector"},

	"TranslateCostFilter": {"GET", "/v1/cost-filters/translate"},

	"ListSavedFilters":    {"GET", "/v1/saved-filters"},
	"ListAllSavedFilters": {"GET", "/v1/saved-filters"},
	"GetSavedFilter":      {"GET", "/v1/saved-filters/{filterId}"},
	"CreateSavedFilter":   {"POST", "/v1/saved-filters"},
	"UpdateSavedFilter":   {"PUT", "/v1/saved-filters/{filterId}"},
	"DeleteSavedFilter":   {"DELETE", "/v1/saved-filters/{filterId}"},

	"ListSegments":     {"GET", "/v1/segments"},
	"ListSegmentsPage": {"GET", "/v1/segments"},
	"CreateSegment":    {"POST", "/v1/segments"},
	"UpdateSegment":    {"PUT", "/v1/segments/{segmentId}"},
	"DeleteSegment":    {"DELETE", "/v1/segments/{segmentId}"},

	"ListVirtualTags":    {"GET", "/v1/virtual-tags"},
	"ListAllVirtualTags": {"GET", "/v1/virtual-tags"},
	"GetVirtualTag":      {"GET", "/v1/virtual-tags/{virtualTagId}"},
	"CreateVirtualTag":   {"POST", "/v1/virtual-tags"},
	"PreviewVirtualTag":  {"POST", "/v1/virtual-tags/preview"},
	"UpdateVirtualTag":   {"PATCH", "/v1/virtual-tags/{virtualTagId}"},
	"DeleteVirtualTag":   {"DELETE", "/v1/virtual-tags/{virtualTagId}"},

	"ListTagKeys":  {"GET", "/v1/tag-keys"},
	"UpdateTagKey": {"PATCH", "/v1/tag-keys/{tagKeyId}"},

	"GetTagPolicy":    {"GET", "/v1/workspaces/{workspaceId}/tag-policy"},
	"UpdateTagPolicy": {"PUT", "/v1/workspaces/{workspaceId}/tag-policy"},

	"ListWorkspaceProviders":  {"GET", "/v1/workspace-providers"},
	"GetWorkspaceProvider":    {"GET", "/v1/workspace-providers/{workspaceProviderId}"},
	"CreateWorkspaceProvider": {"POST", "/v1/workspace-providers"},
	"UpdateWorkspaceProvider": {"PUT", "/v1/workspace-providers/{workspaceProviderId}"},
	"DeleteWorkspaceProvider": {"DELETE", "/v1/workspace-providers/{workspaceProviderId}"},

	"ListApps":    {"GET", "/v1/apps"},
	"ListAllApps": {"GET", "/v1/apps"},
	"GetApp":      {"GET", "/v1/apps/{appId}"},
	"CreateApp":   {"POST", "/v1/apps"},
	"UpdateApp":   {"PUT", "/v1/apps/{appId}"},
	"DeleteApp":   {"DELETE", "/v1/apps/{appId}"},

	"ListCostReportSubscriptions":       {"GET", "/v1/cost-report-subscriptions"},
	"GetCostReportSubscription":         {"GET", "/v1/cost-report-subscriptions/{subscriptionId}"},
	"CreateCostReportSubscription":      {"POST", "/v1/cost-report-subscriptions"},
	"UpdateCostReportSubscription":      {"PATCH", "/v1/cost-report-subscriptions/{subscriptionId}"},
	"DeleteCostReportSubscription":      {"DELETE", "/v1/cost-report-subscriptions/{subscriptionId}"},
	"ActivateCostReportSubscription":    {"POST", "/v1/cost-report-subscriptions/{subscriptionId}/activate"},
	"DeactivateCostReportSubscription":  {"POST", "/v1/cost-report-subscriptions/{subscriptionId}/deactivate"},
	"SendCostReportSubscriptionNow":     {"POST", "/v1/cost-report-subscriptions/{subscriptionId}/send"},
	"ListCostReportSubscriptionRuns":    {"GET", "/v1/cost-report-subscriptions/{subscriptionId}/runs"},
	"ResendCostReportSubscriptionRun":   {"POST", "/v1/cost-report-subscriptions/{subscriptionId}/runs/{runId}/resend"},
	"GetCostReportSubscriptionRun":      {"GET", "/v1/cost-report-subscriptions/{subscriptionId}/runs/{runId}"},
	"DuplicateCostReportSubscription":   {"POST", "/v1/cost-report-subscriptions/{subscriptionId}/duplicate"},
	"BulkUpdateCostReportSubscriptions": {"POST", "/v1/cost-report-subscriptions/bulk"},
	"PreviewCostReportSubscription":     {"POST", "/v1/cost-report-subscriptions/preview"},

	"ListTeams":                  {"GET", "/v1/teams"},
	"ListAllTeams":               {"GET", "/v1/teams"},
	"GetTeam":                    {"GET", "/v1/teams/{teamId}"},
	"CreateTeam":                 {"POST", "/v1/teams"},
	"UpdateTeam":                 {"PUT", "/v1/teams/{teamId}"},
	"DeleteTeam":                 {"DELETE", "/v1/teams/{teamId}"},
	"AddTeamMember":              {"POST", "/v1/teams/{teamId}/members"},
	"UpdateTeamMember":           {"PUT", "/v1/teams/{teamId}/members/{userId}"},
	"RemoveTeamMember":           {"DELETE", "/v1/teams/{teamId}/members/{userId}"},
	"ListTeamWorkspaceAccess":    {"GET", "/v1/teams/{teamId}/workspaces"},
	"ListAllTeamWorkspaceAccess": {"GET", "/v1/teams/{teamId}/workspaces"},
	"SetTeamWorkspaceAccess":     {"PUT", "/v1/teams/{teamId}/workspaces/{workspaceId}"},
	"SetTeamDefaultDashboard":    {"PUT", "/v1/teams/{teamId}/workspaces/{workspaceId}/default-dashboard"},
	"SetTeamReportDefaults":      {"PUT", "/v1/teams/{teamId}/workspaces/{workspaceId}/report-defaults"},
	"RemoveTeamWorkspaceAccess":  {"DELETE", "/v1/teams/{teamId}/workspaces/{workspaceId}"},

	"SubmitCosts": {"POST", "/v1/custom-providers/{providerId}/costs"},

	"SubmitCostEstimate": {"POST", "/v1/cost-estimates"},
	"ApplyCostEstimate":  {"POST", "/v1/cost-estimates/apply"},
	"ListCostEstimates":  {"GET", "/v1/cost-estimates"},
	"GetCostEstimate":    {"GET", "/v1/cost-estimates/{estimateId}"},

	"ListUsers":    {"GET", "/v1/users"},
	"ListAllUsers": {"GET", "/v1/users"},
	"GetUser":      {"GET", "/v1/users/{userId}"},
	"InviteUser":   {"POST", "/v1/users"},

	"ListWorkspaces":    {"GET", "/v1/workspaces"},
	"ListAllWorkspaces": {"GET", "/v1/workspaces"},
	"GetWorkspace":      {"GET", "/v1/workspaces/{workspaceId}"},
	"CreateWorkspace":   {"POST", "/v1/workspaces"},
	"UpdateWorkspace":   {"PUT", "/v1/workspaces/{workspaceId}"},
	"DeleteWorkspace":   {"DELETE", "/v1/workspaces/{workspaceId}"},
}

// notOperations are the exported client methods that send nothing.
var notOperations = map[string]bool{"Workspace": true, "Agent": true, "BaseURL": true, "ResolveWorkspace": true}

type specSchema struct {
	Ref        string                 `json:"$ref"`
	Type       json.RawMessage        `json:"type"`
	Format     string                 `json:"format"`
	Properties map[string]*specSchema `json:"properties"`
	Required   []string               `json:"required"`
	Items      *specSchema            `json:"items"`
	Values     *mapValues             `json:"additionalProperties"`
	AllOf      []*specSchema          `json:"allOf"`
	OneOf      []*specSchema          `json:"oneOf"`
	Extensible []string               `json:"x-extensible-enum"`
	EnumNames  []string               `json:"x-enumNames"`
	Enum       []string               `json:"enum"`
}

// mapValues is additionalProperties: the schema of an object's values, or a bool, which says nothing
// about their type and so leaves Schema nil.
type mapValues struct{ Schema *specSchema }

func (v *mapValues) UnmarshalJSON(raw []byte) error {
	var allowed bool
	if json.Unmarshal(raw, &allowed) == nil {
		return nil
	}
	return json.Unmarshal(raw, &v.Schema)
}

type specContent map[string]struct {
	Schema *specSchema `json:"schema"`
}

type specOperation struct {
	Parameters []struct {
		Name     string `json:"name"`
		In       string `json:"in"`
		Required bool   `json:"required"`
	} `json:"parameters"`
	RequestBody *struct {
		Content specContent `json:"content"`
	} `json:"requestBody"`
	Responses map[string]struct {
		Content specContent `json:"content"`
	} `json:"responses"`
}

type spec struct {
	Paths      map[string]map[string]*specOperation `json:"paths"`
	Components struct {
		Schemas map[string]*specSchema `json:"schemas"`
	} `json:"components"`

	routes  []route
	checked map[checkedPair]bool
}

// checkedPair stops checkFields on a recursive type such as a folder's children.
type checkedPair struct {
	typ    reflect.Type
	schema *specSchema
}

type route struct {
	method, template string
	pattern          *regexp.Regexp
	op               *specOperation
}

var templateParam = regexp.MustCompile(`\{[^}]+\}`)

// The constant names the document the contract test holds the client to, so a release says which
// contract it was built from; make generate rewrites both together.
func TestContractSHA256IsTheContractsDigest(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "public.v1.json"))
	if err != nil {
		t.Fatalf("reading the Public API spec: %v", err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(raw)); got != ContractSHA256 {
		t.Errorf("ContractSHA256 = %s, but testdata/public.v1.json hashes to %s; run make generate", ContractSHA256, got)
	}
}

// loadSpec returns the Public API spec with its own checkFields memory. The document is decoded
// once per test binary and shared read-only: decoding it per call cost each subtest of a loop over
// every method a fraction of a second under -race, minutes in all on a loaded runner.
func loadSpec(t *testing.T) *spec {
	t.Helper()
	parsed, err := parsedSpec()
	if err != nil {
		t.Fatal(err)
	}
	return &spec{Paths: parsed.Paths, Components: parsed.Components, routes: parsed.routes, checked: map[checkedPair]bool{}}
}

var parsedSpec = sync.OnceValues(func() (*spec, error) {
	raw, err := os.ReadFile(filepath.Join("testdata", "public.v1.json"))
	if err != nil {
		return nil, fmt.Errorf("reading the Public API spec: %w", err)
	}
	var s spec
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("decoding the Public API spec: %w", err)
	}
	for template, ops := range s.Paths {
		parts := templateParam.Split(template, -1)
		for i, part := range parts {
			parts[i] = regexp.QuoteMeta(part)
		}
		pattern := regexp.MustCompile("^" + strings.Join(parts, `[^/]+`) + "$")
		for method, op := range ops {
			s.routes = append(s.routes, route{strings.ToUpper(method), template, pattern, op})
		}
	}
	return &s, nil
})

// match finds the operation a request reaches. A literal segment wins over a parameter, as the
// API's router decides, so /v1/providers/collection-status is not read as /v1/providers/{providerId};
// the routes come from a map, so without the rule the pick would change from run to run.
func (s *spec) match(method, path string) *route {
	var best *route
	for i := range s.routes {
		r := &s.routes[i]
		if r.method != method || !r.pattern.MatchString(path) {
			continue
		}
		if best == nil || strings.Count(r.template, "{") < strings.Count(best.template, "{") {
			best = r
		}
	}
	return best
}

// resolve follows $ref and single-member allOf/oneOf wrappers, merging allOf properties.
func (s *spec) resolve(sc *specSchema) *specSchema {
	for sc != nil {
		switch {
		case sc.Ref != "":
			sc = s.Components.Schemas[strings.TrimPrefix(sc.Ref, "#/components/schemas/")]
		case len(sc.OneOf) == 1:
			sc = sc.OneOf[0]
		case len(sc.AllOf) > 0:
			merged := &specSchema{Type: sc.Type, Format: sc.Format, Items: sc.Items, Values: sc.Values, Properties: map[string]*specSchema{}}
			for _, part := range append(sc.AllOf, &specSchema{Properties: sc.Properties}) {
				part = s.resolve(part)
				for k, v := range part.Properties {
					merged.Properties[k] = v
				}
				merged.Required = append(merged.Required, part.Required...)
				// A nullable or defaulted wrapper such as allOf: [$ref: SomeEnum] has no type of its
				// own; without the part's, its field's type would go unchecked.
				if len(merged.Type) == 0 {
					merged.Type, merged.Format, merged.Items, merged.Values = part.Type, part.Format, part.Items, part.Values
				}
			}
			return merged
		default:
			return sc
		}
	}
	return nil
}

// schemaTypes reads type as a set: a 3.0 document writes one name beside nullable, a 3.1 document
// a list such as ["integer","string"] or ["string","null"]. null is left out, since a nil pointer
// or an omitted field carries it.
func schemaTypes(sc *specSchema) map[string]bool {
	set := map[string]bool{}
	var one string
	var many []string
	if json.Unmarshal(sc.Type, &one) == nil {
		set[one] = true
	} else if json.Unmarshal(sc.Type, &many) == nil {
		for _, name := range many {
			set[name] = true
		}
	}
	delete(set, "null")
	return set
}

func isArray(sc *specSchema) bool { return sc != nil && schemaTypes(sc)["array"] }

func jsonSchemaOf(c specContent) *specSchema {
	if c == nil {
		return nil
	}
	return c["application/json"].Schema
}

func successResponse(op *specOperation) (status string, schema *specSchema) {
	for code, r := range op.Responses {
		if strings.HasPrefix(code, "2") {
			return code, jsonSchemaOf(r.Content)
		}
	}
	return "", nil
}

var (
	timeType    = reflect.TypeOf(time.Time{})
	decimalType = reflect.TypeOf(Decimal(""))
)

// reporter is the part of testing.T the checker uses, so a test can collect what it reports.
type reporter interface {
	Helper()
	Errorf(format string, args ...any)
}

// wrongKind says why values of typ cannot be the schema's, or returns "" when they can or the
// schema names no type.
func wrongKind(typ reflect.Type, sc *specSchema) string {
	types := schemaTypes(sc)
	if len(types) == 0 {
		return ""
	}
	if typ == timeType {
		if types["string"] && sc.Format == "date-time" {
			return ""
		}
		return fmt.Sprintf("%s decodes only a date-time string, the schema is type %s format %q", typ, sc.Type, sc.Format)
	}
	if typ == decimalType {
		if types["string"] && sc.Format == "decimal" {
			return ""
		}
		return fmt.Sprintf("%s holds only a decimal string, the schema is type %s format %q", typ, sc.Type, sc.Format)
	}
	var want string
	switch typ.Kind() {
	case reflect.String:
		want = "string"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		want = "integer"
	case reflect.Float32, reflect.Float64:
		want = "number"
	case reflect.Bool:
		want = "boolean"
	case reflect.Struct, reflect.Map:
		want = "object"
	default:
		return ""
	}
	if types[want] {
		return ""
	}
	return fmt.Sprintf("%s is a json %s, the schema is type %s format %q", typ, want, sc.Type, sc.Format)
}

// checkFields fails for every json field of typ, recursively, that the schema does not declare or
// whose Go type cannot hold the schema's values.
func (s *spec) checkFields(r reporter, where string, typ reflect.Type, sc *specSchema) {
	r.Helper()
	sc = s.resolve(sc)
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
		if typ.Kind() == reflect.Slice {
			if !isArray(sc) {
				r.Errorf("%s: %s is a list, the schema is not", where, typ)
				return
			}
			sc = s.resolve(sc.Items)
		}
		typ = typ.Elem()
	}
	if sc == nil {
		return
	}
	if msg := wrongKind(typ, sc); msg != "" {
		r.Errorf("%s: %s", where, msg)
		return
	}
	if typ.Kind() == reflect.Map {
		if sc.Values != nil && sc.Values.Schema != nil {
			s.checkFields(r, where+".*", typ.Elem(), sc.Values.Schema)
		}
		return
	}
	if typ.Kind() != reflect.Struct || typ == timeType {
		return
	}
	pair := checkedPair{typ, sc}
	if s.checked[pair] {
		return
	}
	s.checked[pair] = true
	s.checkStruct(r, where, typ, sc)
}

func (s *spec) checkStruct(r reporter, where string, typ reflect.Type, sc *specSchema) {
	r.Helper()
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && name == "" {
			s.checkStruct(r, where, f.Type, sc)
			continue
		}
		if !f.IsExported() || name == "-" || name == "" {
			continue
		}
		prop, ok := sc.Properties[name]
		if !ok {
			r.Errorf("%s: %s.%s is json %q, which the schema does not declare", where, typ.Name(), f.Name, name)
			continue
		}
		s.checkFields(r, where+"."+name, f.Type, prop)
	}
}

type recorded struct {
	method, path, escaped string
	query                 map[string][]string
	body                  []byte
}

// recorder answers every request with the smallest body its spec operation can decode into, and
// keeps what it received. With id set, path is the escaped path with each occurrence of id replaced
// by the sweep's placeholder, so an escaped ID that holds a slash or a query still matches its one
// route, and the response the recorder picks for it is the same as for the placeholder.
type recorder struct {
	spec *spec
	id   string
	mu   sync.Mutex
	got  []recorded
}

func (rec *recorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := r.URL.Path
	if rec.id != "" {
		path = strings.ReplaceAll(r.URL.EscapedPath(), rec.id, placeholderID)
	}
	rec.mu.Lock()
	rec.got = append(rec.got, recorded{r.Method, path, r.URL.EscapedPath(), r.URL.Query(), body})
	rec.mu.Unlock()

	rt := rec.spec.match(r.Method, path)
	if rt == nil {
		// As the API's problem details: a bare 404 is the proxy's to the client, which retries it
		// for seconds before a request that reached no route fails.
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusNotFound)
		return
	}
	status, schema := successResponse(rt.op)
	if status == "204" || schema == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if isArray(rec.spec.resolve(schema)) {
		_, _ = w.Write([]byte(`[]`))
		return
	}
	_, _ = w.Write([]byte(`{"id":"id-1"}`))
}

// fixedTime is the instant a filled input carries wherever it takes a time.
var fixedTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// filled returns a typ with every exported field set: "1" for a string, so a Decimal holds a valid
// amount too, true, 1, fixedTime, and one element in each slice and map. depth stops a recursive
// type such as a folder's children.
func filled(typ reflect.Type, depth int) reflect.Value {
	v := reflect.New(typ).Elem()
	if depth == 0 {
		return v
	}
	if typ == timeType {
		v.Set(reflect.ValueOf(fixedTime))
		return v
	}
	switch typ.Kind() {
	case reflect.String:
		v.SetString("1")
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(1)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Pointer:
		p := reflect.New(typ.Elem())
		p.Elem().Set(filled(typ.Elem(), depth-1))
		v.Set(p)
	case reflect.Slice:
		v.Set(reflect.Append(v, filled(typ.Elem(), depth-1)))
	case reflect.Map:
		m := reflect.MakeMap(typ)
		m.SetMapIndex(filled(typ.Key(), depth-1), filled(typ.Elem(), depth-1))
		v.Set(m)
	case reflect.Struct:
		for i := 0; i < typ.NumField(); i++ {
			if typ.Field(i).IsExported() {
				v.Field(i).Set(filled(typ.Field(i).Type, depth-1))
			}
		}
	}
	return v
}

// placeholderID is the value the sweeps pass for every string argument.
const placeholderID = "arg-1"

// call invokes a client method with placeholder arguments: id for every string, and for every input
// a zero value, or a filled one when fill is set; no request options.
func call(ctx context.Context, m reflect.Value, id string, fill bool) []reflect.Value {
	ctxType := reflect.TypeOf((*context.Context)(nil)).Elem()
	n := m.Type().NumIn()
	if m.Type().IsVariadic() {
		n--
	}
	args := make([]reflect.Value, n)
	for i := range args {
		in := m.Type().In(i)
		switch {
		case in == ctxType:
			args[i] = reflect.ValueOf(ctx)
		case in.Kind() == reflect.String:
			args[i] = reflect.ValueOf(id).Convert(in)
		case fill:
			// Every pointer, struct and slice spends one level, and the deepest required body
			// fields, a segment split's targets[].segmentId and a cost report's
			// settings.unitCostLabelFilter[].values, sit six levels below the input pointer;
			// their leaves carry a value only from depth 7, and below 5 their parent is not sent
			// at all.
			args[i] = filled(in, 8)
		case in.Kind() == reflect.Pointer && in.Elem().Kind() == reflect.Struct:
			args[i] = reflect.New(in.Elem())
		default:
			args[i] = reflect.Zero(in)
		}
	}
	return m.Call(args)
}

func contractMethods() []string {
	names := make([]string, 0, len(contractOps))
	for name := range contractOps {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// exercise calls the client method name against a recorder of s, with id for every string argument,
// and fails unless the call succeeds and sends a request.
func exercise(t *testing.T, s *spec, name, id string, fill bool) (*recorder, reflect.Value) {
	t.Helper()
	rec := &recorder{spec: s}
	if id != placeholderID {
		rec.id = url.PathEscape(id)
	}
	srv := httptest.NewServer(rec)
	t.Cleanup(srv.Close)
	client := NewClient(WithBaseURL(srv.URL), WithAPIKey("key"), WithWorkspace("ws-default"))

	m := reflect.ValueOf(client).MethodByName(name)
	if !m.IsValid() {
		t.Fatalf("client has no method %s", name)
	}
	out := call(context.Background(), m, id, fill)
	if err, _ := out[len(out)-1].Interface().(error); err != nil {
		if len(rec.got) > 0 {
			t.Fatalf("call failed: %v; first request %s %s?%s", err, rec.got[0].method, rec.got[0].escaped, url.Values(rec.got[0].query).Encode())
		}
		t.Fatalf("call failed: %v", err)
	}
	if len(rec.got) == 0 {
		t.Fatal("sent no request")
	}
	return rec, m
}

func TestClientMatchesPublicAPI(t *testing.T) {
	s := loadSpec(t)
	for _, name := range contractMethods() {
		want := contractOps[name]
		t.Run(name, func(t *testing.T) {
			rec, m := exercise(t, s, name, placeholderID, false)

			first := s.match(rec.got[0].method, rec.got[0].path)
			if first == nil || first.method != want.Method || first.template != want.Path {
				t.Fatalf("first request %s %s, want %s %s", rec.got[0].method, rec.got[0].path, want.Method, want.Path)
			}
			if _, ok := s.Paths[want.Path][strings.ToLower(want.Method)]; !ok {
				t.Fatalf("%s %s is not a Public API operation", want.Method, want.Path)
			}

			var last *route
			for _, got := range rec.got {
				last = s.match(got.method, got.path)
				if last == nil {
					t.Fatalf("%s %s is not a Public API operation", got.method, got.path)
				}
				s.checkRequest(t, last, got, false)
			}

			methodType := m.Type()
			if first.op.RequestBody != nil {
				body := jsonSchemaOf(first.op.RequestBody.Content)
				for i := 0; i < methodType.NumIn(); i++ {
					if in := methodType.In(i); in.Kind() == reflect.Pointer && in.Elem().Kind() == reflect.Struct {
						s.checkFields(t, "request "+in.Elem().Name(), in, body)
					}
				}
			}
			if methodType.NumOut() == 2 {
				_, schema := successResponse(last.op)
				resp := s.resolve(schema)
				ret := methodType.Out(0)
				resp, _ = returned(ret, resp)
				s.checkFields(t, "response", ret, resp)
			}
		})
	}
}

// unsafeID holds every character that would move a request elsewhere if a path segment carried it
// unescaped: a slash changes the route, a question mark starts a query that adds the parameter c,
// and a hash cuts the rest off. An ID that is a whole dot segment cannot be escaped and is refused
// instead, which TestClientRefusesADotSegmentPathID holds.
const unsafeID = "a/../b?c=d#e"

// Every ID a method puts in its path is escaped into one segment, so an ID from a Terraform import
// or an assistant's tool call cannot send a request to another route or add a query parameter. The
// IDs after unsafeID hold dots without being a dot segment, so they are still sent.
func TestClientEscapesEveryPathID(t *testing.T) {
	s := loadSpec(t)
	for _, id := range []string{unsafeID, "...", "a..b", "%2E%2E"} {
		for _, name := range contractMethods() {
			want := contractOps[name]
			t.Run(id+"/"+name, func(t *testing.T) {
				rec, _ := exercise(t, s, name, id, false)
				got := rec.got[0]
				if first := s.match(got.method, got.path); first == nil || first.method != want.Method || first.template != want.Path {
					t.Fatalf("first request %s %s, want %s %s with the ID escaped into its segments", got.method, got.escaped, want.Method, want.Path)
				}
				if strings.Contains(want.Path, "{") && !strings.Contains(got.escaped, url.PathEscape(id)) {
					t.Fatalf("first request %s %s, want the whole ID escaped as %s", got.method, got.escaped, url.PathEscape(id))
				}
				if _, ok := got.query["c"]; ok {
					t.Fatalf("first request %s %s carries the query parameter c from an ID", got.method, got.escaped)
				}
			})
		}
	}
}

// An ID that is a whole . or .. segment would send the request to the parent route, so removing a
// team member by .. would delete the team: every method that puts an ID in its path refuses one,
// in any position, before it sends anything.
func TestClientRefusesADotSegmentPathID(t *testing.T) {
	newClient := func(t *testing.T) (*Client, *recorder) {
		t.Helper()
		rec := &recorder{spec: loadSpec(t)}
		srv := httptest.NewServer(rec)
		t.Cleanup(srv.Close)
		return NewClient(WithBaseURL(srv.URL), WithAPIKey("key"), WithWorkspace("ws-default")), rec
	}
	refused := func(t *testing.T, rec *recorder, err error, method string) {
		t.Helper()
		if err == nil {
			t.Fatal("call succeeded, want an error refusing the dot segment")
		}
		if !strings.Contains(err.Error(), method+" /v1/") {
			t.Errorf("error %q does not name the method %s and the path", err, method)
		}
		if len(rec.got) > 0 {
			t.Fatalf("sent %s %s, want no request", rec.got[0].method, rec.got[0].escaped)
		}
	}
	for _, id := range []string{"..", "."} {
		for _, name := range contractMethods() {
			want := contractOps[name]
			if !strings.Contains(want.Path, "{") {
				continue
			}
			t.Run(id+"/"+name, func(t *testing.T) {
				client, rec := newClient(t)
				out := call(context.Background(), reflect.ValueOf(client).MethodByName(name), id, false)
				err, _ := out[len(out)-1].Interface().(error)
				refused(t, rec, err, want.Method)
			})
		}
		t.Run(id+"/parent", func(t *testing.T) {
			client, rec := newClient(t)
			refused(t, rec, client.RemoveTeamWorkspaceAccess(context.Background(), id, "ws_1"), http.MethodDelete)
		})
	}
}

// returned is the part of a resolved response a method's result holds, and its path below the
// response: a ListAll method returns the pages' data rather than a page.
func returned(ret reflect.Type, resp *specSchema) (*specSchema, string) {
	if ret.Kind() == reflect.Slice && !isArray(resp) && resp != nil && resp.Properties["data"] != nil {
		return resp.Properties["data"], ".data"
	}
	return resp, ""
}

// A zero input sends no optional query parameter, so a filter the client and the spec spell
// differently passes the pass above and is silently ignored by the API.
func TestClientOptionalParametersMatchPublicAPI(t *testing.T) {
	s := loadSpec(t)
	for _, name := range contractMethods() {
		t.Run(name, func(t *testing.T) {
			rec, _ := exercise(t, s, name, placeholderID, true)
			for _, got := range rec.got {
				rt := s.match(got.method, got.path)
				if rt == nil {
					t.Fatalf("%s %s is not a Public API operation", got.method, got.path)
				}
				s.checkRequest(t, rt, got, true)
			}
		})
	}
}

// checkRequest fails a request the operation would refuse. A zero input leaves the caller's own
// required fields unset, so only workspaceId, which the client fills in from its default, must be
// present then; strict, for a filled input, requires every required query parameter and body field,
// at any depth of the body, so a dropped or renamed tag on one fails here rather than as a 400 on
// every call.
func (s *spec) checkRequest(t reporter, rt *route, got recorded, strict bool) {
	t.Helper()
	where := got.method + " " + rt.template
	params := map[string]bool{}
	for _, p := range rt.op.Parameters {
		if p.In != "query" {
			continue
		}
		params[p.Name] = true
		if p.Required && (strict || p.Name == "workspaceId") && len(got.query[p.Name]) == 0 {
			t.Errorf("%s: missing required %s query parameter", where, p.Name)
		}
	}
	for key := range got.query {
		if !params[key] {
			t.Errorf("%s: query parameter %q is not declared", where, key)
		}
	}

	if rt.op.RequestBody == nil {
		if len(got.body) > 0 && string(got.body) != "null" {
			t.Errorf("%s: sent a body the operation does not take: %s", where, got.body)
		}
		return
	}
	body := s.resolve(jsonSchemaOf(rt.op.RequestBody.Content))
	var sent map[string]json.RawMessage
	if err := json.Unmarshal(got.body, &sent); err != nil {
		t.Errorf("%s: body is not a JSON object: %s", where, got.body)
		return
	}
	for key := range sent {
		if _, ok := body.Properties[key]; !ok {
			t.Errorf("%s: body field %q is not declared", where, key)
		}
	}
	if strict {
		s.checkRequired(t, where, "", body, got.body)
		return
	}
	for _, key := range body.Required {
		if key == "workspaceId" && len(sent[key]) == 0 {
			t.Errorf("%s: body is missing required %s", where, key)
		}
	}
}

// checkRequired fails every required property missing from an object the body sends at path, and
// descends into each sent property and array item the schema declares.
func (s *spec) checkRequired(t reporter, where, path string, sc *specSchema, raw json.RawMessage) {
	t.Helper()
	sc = s.resolve(sc)
	if sc == nil {
		return
	}
	if isArray(sc) {
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) == nil {
			for _, item := range items {
				s.checkRequired(t, where, path+"[]", sc.Items, item)
			}
		}
		return
	}
	var sent map[string]json.RawMessage
	if json.Unmarshal(raw, &sent) != nil || sent == nil {
		return
	}
	prefix := ""
	if path != "" {
		prefix = path + "."
	}
	for _, key := range sc.Required {
		if len(sent[key]) == 0 {
			t.Errorf("%s: body is missing required %s%s", where, prefix, key)
		}
	}
	for key, value := range sent {
		if prop, ok := sc.Properties[key]; ok {
			s.checkRequired(t, where, prefix+key, prop, value)
		}
	}
}

// collected is a reporter that keeps what the checker reports instead of failing a test.
type collected []string

func (c *collected) Helper() {}

func (c *collected) Errorf(format string, args ...any) { *c = append(*c, fmt.Sprintf(format, args...)) }

func TestContractCheckerRefusesAWrongType(t *testing.T) {
	components := `{
		"Amount": {"type": "string", "format": "decimal"},
		"Status": {"type": "string", "enum": ["active", "paused"]}
	}`
	tests := []struct {
		name    string
		goType  reflect.Type
		schema  string
		refused bool
	}{
		{"int against a string", reflect.TypeOf(0), `{"type": "string"}`, true},
		{"float64 against a decimal string", reflect.TypeOf(0.0), `{"type": "string", "format": "decimal"}`, true},
		{"float64 against a referenced decimal", reflect.TypeOf(0.0), `{"$ref": "#/components/schemas/Amount"}`, true},
		{"time.Time against a date", timeType, `{"type": "string", "format": "date"}`, true},
		{"string against an integer", reflect.TypeOf(""), `{"type": "integer", "format": "int32"}`, true},
		{"Decimal against a number", reflect.TypeOf(Decimal("")), `{"type": "number", "format": "double"}`, true},
		{"bool against a string", reflect.TypeOf(false), `{"type": "string"}`, true},
		{"map against a string", reflect.TypeOf(map[string]string{}), `{"type": "string"}`, true},
		{"int against a nullable enum wrapper", reflect.TypeOf(0), `{"allOf": [{"$ref": "#/components/schemas/Status"}], "nullable": true}`, true},
		{"int against a nullable string list", reflect.TypeOf(new(int)), `{"type": ["string", "null"]}`, true},
		{"Decimal against a string with no format", reflect.TypeOf(Decimal("")), `{"type": "string"}`, true},
		{"Decimal against a currency code", reflect.TypeOf(new(Decimal)), `{"type": "string", "pattern": "^[A-Z]{3}$", "nullable": true}`, true},
		{"string map against number values", reflect.TypeOf(map[string]string{}), `{"type": "object", "additionalProperties": {"type": "number"}}`, true},
		{"string map against object values", reflect.TypeOf(map[string]string{}), `{"type": "object", "nullable": true, "additionalProperties": {"type": "object"}}`, true},
		{"int map against referenced enum values", reflect.TypeOf(map[string]int{}), `{"type": "object", "additionalProperties": {"$ref": "#/components/schemas/Status"}}`, true},
		{"struct map whose values lack its field", reflect.TypeOf(map[string]struct {
			Name string `json:"name"`
		}{}), `{"type": "object", "additionalProperties": {"type": "object", "properties": {"label": {"type": "string"}}}}`, true},

		{"int against an integer or string union", reflect.TypeOf(0), `{"type": ["integer", "string"], "format": "int32"}`, false},
		{"string pointer against a nullable string list", reflect.TypeOf(new(string)), `{"type": ["string", "null"]}`, false},
		{"string pointer against a nullable string", reflect.TypeOf(new(string)), `{"type": "string", "nullable": true}`, false},
		{"Decimal against a referenced decimal", reflect.TypeOf(Decimal("")), `{"$ref": "#/components/schemas/Amount"}`, false},
		{"string against a nullable enum wrapper", reflect.TypeOf(""), `{"allOf": [{"$ref": "#/components/schemas/Status"}], "nullable": true}`, false},
		{"time.Time against a date-time", timeType, `{"type": "string", "format": "date-time"}`, false},
		{"float64 against a number", reflect.TypeOf(0.0), `{"type": "number", "format": "double"}`, false},
		{"map against an object", reflect.TypeOf(map[string]string{}), `{"type": "object"}`, false},
		{"Decimal pointer against a nullable decimal", reflect.TypeOf(new(Decimal)), `{"type": ["string", "null"], "format": "decimal"}`, false},
		{"Decimal against a nullable decimal wrapper", reflect.TypeOf(Decimal("")), `{"allOf": [{"$ref": "#/components/schemas/Amount"}], "nullable": true}`, false},
		{"string map against string values", reflect.TypeOf(map[string]string{}), `{"type": "object", "additionalProperties": {"type": "string"}}`, false},
		{"string map against a closed object", reflect.TypeOf(map[string]string{}), `{"type": "object", "additionalProperties": false}`, false},
		{"Decimal map against referenced decimal values", reflect.TypeOf(map[string]Decimal{}), `{"type": "object", "additionalProperties": {"$ref": "#/components/schemas/Amount"}}`, false},
		{"any map against number values", reflect.TypeOf(map[string]any{}), `{"type": "object", "additionalProperties": {"type": "number"}}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &spec{checked: map[checkedPair]bool{}}
			if err := json.Unmarshal([]byte(components), &s.Components.Schemas); err != nil {
				t.Fatal(err)
			}
			prop := &specSchema{}
			if err := json.Unmarshal([]byte(tt.schema), prop); err != nil {
				t.Fatal(err)
			}
			typ := reflect.StructOf([]reflect.StructField{{Name: "Field", Type: tt.goType, Tag: `json:"field"`}})
			var errs collected
			s.checkFields(&errs, "response", typ, &specSchema{Type: json.RawMessage(`"object"`), Properties: map[string]*specSchema{"field": prop}})
			if refused := len(errs) > 0; refused != tt.refused {
				t.Errorf("refused = %v, want %v; reported %q", refused, tt.refused, errs)
			}
		})
	}
}

func TestContractCheckerRefusesAMissingRequiredField(t *testing.T) {
	components := `{
		"Grouping": {"type": "object", "required": ["dimension"], "properties": {"dimension": {"type": "string"}, "key": {"type": "string"}}}
	}`
	op := `{
		"parameters": [
			{"name": "workspaceId", "in": "query", "required": true},
			{"name": "startDate", "in": "query", "required": true},
			{"name": "groupBy", "in": "query"}
		],
		"requestBody": {"content": {"application/json": {"schema": {
			"type": "object",
			"required": ["workspaceId", "name"],
			"properties": {
				"workspaceId": {"type": "string"},
				"name": {"type": "string"},
				"note": {"type": "string"},
				"period": {"type": "object", "required": ["start"], "properties": {"start": {"type": "string"}, "end": {"type": "string"}}},
				"groupBy": {"type": "array", "items": {"$ref": "#/components/schemas/Grouping"}}
			}
		}}}}
	}`
	complete := url.Values{"workspaceId": {"ws"}, "startDate": {"2026-01-01"}}
	tests := []struct {
		name    string
		query   url.Values
		body    string
		strict  bool
		missing []string
	}{
		{"filled, every required field sent", complete, `{"workspaceId": "ws", "name": "n", "period": {"start": "s"}, "groupBy": [{"dimension": "Region"}]}`, true, nil},
		{"filled, required startDate missing", url.Values{"workspaceId": {"ws"}}, `{"workspaceId": "ws", "name": "n"}`, true, []string{"startDate"}},
		{"filled, required body name missing", complete, `{"workspaceId": "ws", "note": "x"}`, true, []string{"name"}},
		{"filled, required workspaceId missing from both", url.Values{"startDate": {"2026-01-01"}}, `{"name": "n"}`, true, []string{"workspaceId", "workspaceId"}},
		{"filled, nested object missing its required start", complete, `{"workspaceId": "ws", "name": "n", "period": {"end": "e"}}`, true, []string{"period.start"}},
		{"filled, one array item missing its required dimension", complete, `{"workspaceId": "ws", "name": "n", "groupBy": [{"dimension": "Region"}, {"key": "k"}]}`, true, []string{"groupBy[].dimension"}},
		{"zero, required startDate and name missing", url.Values{"workspaceId": {"ws"}}, `{"workspaceId": "ws"}`, false, nil},
		{"zero, nested required start and dimension missing", complete, `{"workspaceId": "ws", "name": "n", "period": {}, "groupBy": [{}]}`, false, nil},
		{"zero, required workspaceId missing from both", url.Values{}, `{}`, false, []string{"workspaceId", "workspaceId"}},
	}
	named := regexp.MustCompile(`missing required (\S+)`)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &spec{}
			if err := json.Unmarshal([]byte(components), &s.Components.Schemas); err != nil {
				t.Fatal(err)
			}
			rt := &route{method: "POST", template: "/v1/things", op: &specOperation{}}
			if err := json.Unmarshal([]byte(op), rt.op); err != nil {
				t.Fatal(err)
			}
			var errs collected
			s.checkRequest(&errs, rt, recorded{method: "POST", path: "/v1/things", query: tt.query, body: []byte(tt.body)}, tt.strict)
			var missing []string
			for _, e := range errs {
				m := named.FindStringSubmatch(e)
				if m == nil {
					t.Fatalf("reported %q, which names no missing required field", e)
				}
				missing = append(missing, m[1])
			}
			if !reflect.DeepEqual(missing, tt.missing) {
				t.Errorf("reported missing %q, want %q: %q", missing, tt.missing, errs)
			}
		})
	}
}

// TestContractCoversEveryMethod keeps contractOps complete: an exported method missing from it
// would escape the contract check.
func TestContractCoversEveryMethod(t *testing.T) {
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	// A scan that finds nothing passes every check below, so it must find at least the methods
	// contractOps already names.
	scanned := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !fn.Name.IsExported() {
				continue
			}
			star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
			if !ok {
				continue
			}
			if recv, ok := star.X.(*ast.Ident); !ok || recv.Name != "Client" {
				continue
			}
			if _, listed := contractOps[fn.Name.Name]; listed {
				scanned++
			} else if !notOperations[fn.Name.Name] {
				t.Errorf("%s: (*Client).%s is not in contractOps", file, fn.Name.Name)
			}
		}
	}
	if scanned < len(contractOps) {
		t.Errorf("found %d (*Client) methods named in contractOps across %d Go files, want %d: the scan no longer sees the client", scanned, len(files), len(contractOps))
	}
}

const (
	notYetWrapped = "not yet wrapped"
	readsOnlyID   = "a create reads only the id, then returns the object it reads back"
)

// unwrapped is what the Public API declares and the client does not expose, each with its reason: an
// operation as "METHOD path", a query parameter as "METHOD path?name", a response property as
// "METHOD path response.a[].b". An entry is a known gap, not a promise to keep it.
var unwrapped = map[string]string{
	"POST /v1/business-metrics response.createdAt":                readsOnlyID,
	"POST /v1/business-metrics response.gapFill":                  readsOnlyID,
	"POST /v1/business-metrics response.granularity":              readsOnlyID,
	"POST /v1/business-metrics response.labelColumns":             readsOnlyID,
	"POST /v1/business-metrics response.name":                     readsOnlyID,
	"POST /v1/business-metrics response.rollUp":                   readsOnlyID,
	"POST /v1/business-metrics response.unit":                     readsOnlyID,
	"POST /v1/business-metrics response.updatedAt":                readsOnlyID,
	"POST /v1/cost-alerts response.name":                          readsOnlyID,
	"POST /v1/cost-alerts/{alertId}/duplicate response.name":      readsOnlyID,
	"POST /v1/cost-report-subscriptions response.name":            readsOnlyID,
	"POST /v1/cost-reports response.title":                        readsOnlyID,
	"POST /v1/dashboards response.title":                          readsOnlyID,
	"POST /v1/dashboards/{dashboardId}/widgets response.title":    readsOnlyID,
	"POST /v1/folders response.title":                             readsOnlyID,
	"POST /v1/saved-filters response.title":                       readsOnlyID,
	"POST /v1/users response.email":                               readsOnlyID,
	"POST /v1/virtual-tags response.key":                          readsOnlyID,
	"POST /v1/workspaces response.name":                           readsOnlyID,
	"DELETE /v1/custom-providers/{providerId}/uploads/{uploadId}": notYetWrapped,
	"DELETE /v1/tag-keys/{tagKeyId}":                              notYetWrapped,
	"GET /v1/contracting/data-processing-agreement":               notYetWrapped,
	"GET /v1/custom-providers/{providerId}/uploads":               notYetWrapped,
	"GET /v1/custom-providers/{providerId}/uploads/{uploadId}":    notYetWrapped,
	"GET /v1/entitlement response.ladder[].selfServeAvailable":    notYetWrapped,
	"GET /v1/exchange-rates/currencies":                           notYetWrapped,
	"GET /v1/exchange-rates/rate":                                 notYetWrapped,
	"GET /v1/me response.clusterId":                               notYetWrapped,
	"GET /v1/ping":                                                notYetWrapped,
	"GET /v1/providers/available":                                 notYetWrapped,
	"GET /v1/providers/{providerId}/sync-history":                 notYetWrapped,
	"GET /v1/providers?type":                                      notYetWrapped,
	"GET /v1/tag-keys/{tagKeyId}":                                 notYetWrapped,
	"GET /v1/workspaces/{workspaceId}/exchange-rates/policy":      notYetWrapped,
	"POST /v1/custom-providers/{providerId}/uploads":              notYetWrapped,
	"POST /v1/kubernetes/reports":                                 "the Kubernetes agent sends it through its own reporter, which imports no SDK",
}

// TestContractItemsAreWrappedOrListed runs the contract check the other way: an operation no method
// sends, a query parameter a filled input never sends, or a response property no field of the
// method's result reads fails unless unwrapped lists it, and an entry the client now wraps fails
// too, so a gap in the client is one someone chose rather than one nobody saw.
func TestContractItemsAreWrappedOrListed(t *testing.T) {
	s := loadSpec(t)
	wrapped := map[string]bool{}
	for path, ops := range s.Paths {
		for method := range ops {
			wrapped[strings.ToUpper(method)+" "+path] = false
		}
	}
	for _, name := range contractMethods() {
		t.Run(name, func(t *testing.T) {
			rec, m := exercise(t, s, name, placeholderID, true)
			for i, got := range rec.got {
				rt := s.match(got.method, got.path)
				if rt == nil {
					t.Fatalf("%s %s is not a Public API operation", got.method, got.path)
				}
				op := rt.method + " " + rt.template
				wrapped[op] = true
				for _, p := range rt.op.Parameters {
					if p.In == "query" {
						wrapped[op+"?"+p.Name] = wrapped[op+"?"+p.Name] || len(got.query[p.Name]) > 0
					}
				}
				if m.Type().NumOut() == 2 {
					decoded := m.Type().Out(0)
					if i < len(rec.got)-1 {
						// A create decodes its POST's answer into createdRef, then returns the
						// object its GET reads back; any other earlier request decodes into a type
						// this walk does not know.
						if rt.method != http.MethodPost {
							t.Fatalf("%s is sent before the last request, and only a create's POST is known to decode into createdRef", op)
						}
						decoded = reflect.TypeOf(createdRef{})
					}
					_, schema := successResponse(rt.op)
					resp, at := returned(decoded, s.resolve(schema))
					s.readProperties(wrapped, op+" response"+at, decoded, resp, map[checkedPair]bool{})
				}
			}
		})
	}
	if t.Failed() {
		return
	}
	items := make([]string, 0, len(wrapped))
	for item := range wrapped {
		items = append(items, item)
	}
	sort.Strings(items)
	for _, item := range items {
		_, listed := unwrapped[item]
		switch {
		case !wrapped[item] && !listed:
			t.Errorf("%s: the Public API declares it and the client does not wrap it; wrap it, or list it in unwrapped with the reason", item)
		case wrapped[item] && listed:
			t.Errorf("%s: unwrapped lists it, but the client now wraps it; remove the entry", item)
		}
	}
	for item := range unwrapped {
		if _, declared := wrapped[item]; !declared {
			t.Errorf("%s: unwrapped lists it, but no wrapped operation declares it; remove the entry", item)
		}
	}
}

// readProperties marks in seen, under path, each property of a response schema: true once a json
// field of typ reads it, false while none does. It unwraps as checkFields does and does not descend
// below a property no field reads; stack stops a recursive type such as a folder's children.
func (s *spec) readProperties(seen map[string]bool, path string, typ reflect.Type, raw *specSchema, stack map[checkedPair]bool) {
	pair := checkedPair{typ, raw}
	if stack[pair] {
		return
	}
	stack[pair] = true
	defer delete(stack, pair)
	sc := s.resolve(raw)
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
		if typ.Kind() == reflect.Slice {
			if !isArray(sc) {
				return
			}
			sc, path = s.resolve(sc.Items), path+"[]"
		}
		typ = typ.Elem()
	}
	if sc == nil {
		return
	}
	if typ.Kind() == reflect.Map {
		if sc.Values != nil && sc.Values.Schema != nil {
			s.readProperties(seen, path+".*", typ.Elem(), sc.Values.Schema, stack)
		}
		return
	}
	if typ.Kind() != reflect.Struct || typ == timeType {
		return
	}
	fields := map[string]reflect.Type{}
	jsonFields(typ, fields)
	for name, prop := range sc.Properties {
		key := path + "." + name
		field, ok := fields[name]
		seen[key] = seen[key] || ok
		if ok {
			s.readProperties(seen, key, field, prop, stack)
		}
	}
}

// jsonFields collects the json name and type of each field of typ that encoding/json reads,
// including those of an embedded struct, as checkStruct walks them.
func jsonFields(typ reflect.Type, into map[string]reflect.Type) {
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && name == "" {
			jsonFields(f.Type, into)
			continue
		}
		if f.IsExported() && name != "-" && name != "" {
			into[name] = f.Type
		}
	}
}
