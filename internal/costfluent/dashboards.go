package costfluent

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// Dashboard represents a custom dashboard
type Dashboard struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	IsDefault    bool   `json:"isDefault"`
	DateInterval string `json:"dateInterval"`
	DateBin      string `json:"dateBin"`
	// StartDate and EndDate are a custom range's first and last day, YYYY-MM-DD; nil for a preset.
	StartDate *string `json:"startDate,omitempty"`
	EndDate   *string `json:"endDate,omitempty"`
	// SavedFilterID is the saved filter every report widget is read through, on top of its
	// report's own filter; nil for none.
	SavedFilterID *string `json:"savedFilterId,omitempty"`
	// Description is what the dashboard is for, in plain text; nil for none.
	Description *string `json:"description,omitempty"`
	// Tags are its labels, in the spelling first given; empty for none.
	Tags []string `json:"tags"`
	// OwnerID is the member answerable for it; nil when none is named.
	OwnerID *string `json:"ownerId,omitempty"`
	// Restricted is true when only the principals its access list names reach it
	// (GetDashboardAccess).
	Restricted bool `json:"restricted"`
	// Context is the comparison and grouping the dashboard lends its report widgets.
	Context   DashboardContext `json:"context"`
	Widgets   []Widget         `json:"widgets"`
	CreatedAt time.Time        `json:"createdAt"`
	// ETag is the stored version this response carried, to send back with IfMatch. Empty from a
	// list, which carries no versions.
	ETag string `json:"-"`
}

func (d *Dashboard) setETag(etag string) { d.ETag = etag }

// DashboardContext is the comparison, grouping and amount a dashboard lends its report widgets:
// the comparison every report widget without its own reads, the grouping only the widgets whose
// UseDashboardGrouping is true, and the amount every report widget reads in place of its report's.
// A write naming a context replaces every member whole, so a nil member clears it.
type DashboardContext struct {
	// ComparisonMode is "previousPeriod" or "samePeriodLastYear"; nil compares nothing.
	ComparisonMode *string `json:"comparisonMode,omitempty"`
	// GroupBy is up to four slots as a cost report's GroupBy takes them; empty for none.
	GroupBy []Grouping `json:"groupBy,omitempty"`
	// Amount is "billed", "effective", "list" or "contracted"; nil reads each report's own.
	Amount *string `json:"amount,omitempty"`
}

// Widget types, spelled the same by a create and a read. A budget widget names its budget in
// BudgetID and has no report, display, content or options.
const (
	WidgetTypeCostReport = "costReport"
	WidgetTypeText       = "text"
	WidgetTypeBudget     = "budget"
)

// Widget displays: how a report widget draws its report.
const (
	WidgetDisplayChart = "chart"
	WidgetDisplayTable = "table"
	WidgetDisplayKPI   = "kpi"
)

// Widget represents a dashboard widget: a saved cost report drawn as a chart, a table or a KPI,
// a text widget's words, or a budget widget.
type Widget struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	// CostReportID is the report a report widget renders; nil on a text or budget widget or once
	// the report is deleted.
	CostReportID *string `json:"costReportId,omitempty"`
	// BudgetID is the budget a budget widget shows; nil on a report or text widget or once the
	// budget is deleted.
	BudgetID *string `json:"budgetId,omitempty"`
	// Display is how a report widget draws its report; nil on a text or budget widget.
	Display *string `json:"display,omitempty"`
	// Content is a text widget's words; nil on a report or budget widget.
	Content  *string        `json:"content,omitempty"`
	Title    string         `json:"title"`
	Position WidgetPosition `json:"position"`
	Config   map[string]any `json:"config,omitempty"`
	// Options are the widget's own settings, the typed form of Config.
	Options WidgetOptions `json:"options"`
	// ETag is the stored version this response carried, to send back with IfMatch. Empty from a
	// list, which carries no versions.
	ETag string `json:"-"`
}

func (w *Widget) setETag(etag string) { w.ETag = etag }

// Chart palettes a report widget's chart draws in.
const (
	ChartPaletteDefault    = "default"
	ChartPaletteMuted      = "muted"
	ChartPaletteVivid      = "vivid"
	ChartPaletteMonochrome = "monochrome"
)

// WidgetOptions are a report widget's own settings. A nil member is unset: on an update it leaves
// the widget's value as it is.
type WidgetOptions struct {
	// Palette is one of the ChartPalette constants; nil draws the default.
	Palette *string `json:"palette,omitempty"`
	// Table is how a table widget lays out its read; on an update it replaces the widget's table
	// whole, and nil leaves it as it is.
	Table *WidgetTableOptions `json:"table,omitempty"`
	// Range is the window, bin and comparison the widget reads in place of the dashboard's; on an
	// update it replaces the widget's range whole, an empty one following the dashboard again, and
	// nil leaves it as it is.
	Range *WidgetRange `json:"range,omitempty"`
	// UseDashboardGrouping is whether a report widget reads its dashboard's grouping in place of its
	// report's; nil leaves it as it is.
	UseDashboardGrouping *bool `json:"useDashboardGrouping,omitempty"`
}

// WidgetRange is a report widget's own window, bin and comparison. A nil member follows the
// dashboard (the window and the bin) or the report (the comparison).
type WidgetRange struct {
	// DateInterval is a dashboard's interval, such as "last12Months"; "custom" takes StartDate and EndDate.
	DateInterval *string `json:"dateInterval,omitempty"`
	// StartDate and EndDate are the days of a custom window, as YYYY-MM-DD.
	StartDate *string `json:"startDate,omitempty"`
	EndDate   *string `json:"endDate,omitempty"`
	// DateBin is "hour", "day", "week", "month", "quarter" or "cumulative"; "hour" reads the UTC
	// hours of the connections that keep hourly cost.
	DateBin *string `json:"dateBin,omitempty"`
	// ComparisonMode is "previousPeriod" or "samePeriodLastYear", which turns the widget's comparison on.
	ComparisonMode *string `json:"comparisonMode,omitempty"`
}

// Table widget views: each group beside the previous period, one column per period, or the rows.
const (
	WidgetTableViewGroup  = "group"
	WidgetTableViewPeriod = "period"
	WidgetTableViewRows   = "rows"
)

// Table widget sorts, the column the groups are ordered by.
const (
	WidgetTableSortCost          = "cost"
	WidgetTableSortChange        = "change"
	WidgetTableSortChangePercent = "changePercent"
	WidgetTableSortName          = "name"
)

// Sort directions.
const (
	SortAscending  = "ascending"
	SortDescending = "descending"
)

// WidgetTableOptions are how a table widget lays out its read. View applies to every table; the
// other members to the group view alone. A nil member reads as the default table: by group, by
// cost descending, every group, the currency's decimals and no comparison column.
type WidgetTableOptions struct {
	// View is one of the WidgetTableView constants.
	View *string `json:"view,omitempty"`
	// Sort is one of the WidgetTableSort constants.
	Sort *string `json:"sort,omitempty"`
	// Direction is SortAscending or SortDescending.
	Direction     *string `json:"direction,omitempty"`
	HideEmptyRows *bool   `json:"hideEmptyRows,omitempty"`
	// Top is the groups shown, 1 to 100, the rest folded into Other for each currency.
	Top *int `json:"top,omitempty"`
	// Decimals is the decimal places each figure shows, 0 to 4.
	Decimals          *int  `json:"decimals,omitempty"`
	ShowPreviousCost  *bool `json:"showPreviousCost,omitempty"`
	ShowChange        *bool `json:"showChange,omitempty"`
	ShowChangePercent *bool `json:"showChangePercent,omitempty"`
}

// WidgetPosition defines widget placement on the dashboard grid
type WidgetPosition struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// DashboardsListResponse is the response for listing dashboards
type DashboardsListResponse = ListResponse[Dashboard]

// ListDashboards returns paginated dashboards
func (c *Client) ListDashboards(ctx context.Context, workspaceID string, opts *PageOptions) (*DashboardsListResponse, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/dashboards", workspaceID, nil)
	if err != nil {
		return nil, err
	}
	opts.apply(req)

	var resp DashboardsListResponse
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// ListAllDashboards fetches all dashboards across all pages
func (c *Client) ListAllDashboards(ctx context.Context, workspaceID string, pageSize int) ([]Dashboard, error) {
	return listAll(pageSize, func(p *PageOptions) (*ListResponse[Dashboard], error) {
		return c.ListDashboards(ctx, workspaceID, p)
	})
}

// GetDashboard returns a single dashboard by ID
func (c *Client) GetDashboard(ctx context.Context, workspaceID, id string) (*Dashboard, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/dashboards/"+url.PathEscape(id), workspaceID, nil)
	if err != nil {
		return nil, err
	}

	var dashboard Dashboard
	if err := c.do(req, &dashboard); err != nil {
		return nil, err
	}
	return &dashboard, nil
}

// CreateDashboardInput for creating a new dashboard. WorkspaceID falls back to the client's
// default workspace.
type CreateDashboardInput struct {
	WorkspaceID  string  `json:"workspaceId"`
	Title        string  `json:"title"`
	IsDefault    bool    `json:"isDefault,omitempty"`
	DateInterval *string `json:"dateInterval,omitempty"`
	DateBin      *string `json:"dateBin,omitempty"`
	// StartDate and EndDate are required with a "custom" DateInterval and ignored otherwise.
	StartDate *string `json:"startDate,omitempty"`
	EndDate   *string `json:"endDate,omitempty"`
	// Description is plain text of at most 500 characters.
	Description *string `json:"description,omitempty"`
	// Tags are at most ten labels of at most 40 characters; tags differing only in case are one.
	Tags []string `json:"tags,omitempty"`
	// OwnerID is a member who can view the workspace's dashboards; the creating member when nil.
	OwnerID *string `json:"ownerId,omitempty"`
	// Context is the comparison and grouping the dashboard lends its report widgets; nil for none.
	Context *DashboardContext `json:"context,omitempty"`
}

// CreateDashboard creates a new dashboard and returns it as stored
func (c *Client) CreateDashboard(ctx context.Context, input *CreateDashboardInput) (*Dashboard, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	req, err := c.newCreateRequest(ctx, "/v1/dashboards", &body)
	if err != nil {
		return nil, err
	}

	var created createdRef
	if err := c.do(req, &created); err != nil {
		return nil, err
	}
	return readCreated(created.ID, func() (*Dashboard, error) {
		return c.GetDashboard(ctx, body.WorkspaceID, created.ID)
	})
}

// UpdateDashboardInput for updating a dashboard; unset fields are left as they are
type UpdateDashboardInput struct {
	Title        *string `json:"title,omitempty"`
	DateInterval *string `json:"dateInterval,omitempty"`
	DateBin      *string `json:"dateBin,omitempty"`
	// StartDate and EndDate are required with a "custom" DateInterval and ignored otherwise.
	StartDate *string `json:"startDate,omitempty"`
	EndDate   *string `json:"endDate,omitempty"`
	// Description replaces the description; a pointer to "" clears it.
	Description *string `json:"description,omitempty"`
	// Tags replaces the tags; a pointer to an empty slice clears them.
	Tags *[]string `json:"tags,omitempty"`
	// OwnerID names another member who can view the workspace's dashboards as owner.
	OwnerID *string `json:"ownerId,omitempty"`
	// Context replaces the dashboard's comparison and grouping whole, a pointer to an empty one
	// clearing both; nil leaves them as they are.
	Context *DashboardContext `json:"context,omitempty"`
}

// UpdateDashboard updates an existing dashboard
func (c *Client) UpdateDashboard(ctx context.Context, workspaceID, id string, input *UpdateDashboardInput, opts ...RequestOption) (*Dashboard, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodPut, "/v1/dashboards/"+url.PathEscape(id), workspaceID, input)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)

	var dashboard Dashboard
	if err := c.do(req, &dashboard); err != nil {
		return nil, err
	}
	return &dashboard, nil
}

// DeleteDashboard removes a dashboard
func (c *Client) DeleteDashboard(ctx context.Context, workspaceID, id string, opts ...RequestOption) error {
	req, err := c.newWorkspaceRequest(ctx, http.MethodDelete, "/v1/dashboards/"+url.PathEscape(id), workspaceID, nil)
	if err != nil {
		return err
	}
	applyOptions(req, opts)
	return c.do(req, nil)
}

// setDashboardSavedFilterBody always carries savedFilterId, so nil detaches the filter.
type setDashboardSavedFilterBody struct {
	WorkspaceID   string  `json:"workspaceId"`
	SavedFilterID *string `json:"savedFilterId"`
}

// SetDashboardSavedFilter attaches a saved filter of the same workspace to a dashboard, or with a
// nil savedFilterID detaches the one attached. WorkspaceID falls back to the client's default
// workspace.
func (c *Client) SetDashboardSavedFilter(ctx context.Context, workspaceID, id string, savedFilterID *string, opts ...RequestOption) (*Dashboard, error) {
	ws, err := c.requireWorkspace(workspaceID)
	if err != nil {
		return nil, err
	}
	body := setDashboardSavedFilterBody{WorkspaceID: ws, SavedFilterID: savedFilterID}
	req, err := c.newRequest(ctx, http.MethodPut, "/v1/dashboards/"+url.PathEscape(id)+"/saved-filter", &body)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)

	var dashboard Dashboard
	if err := c.do(req, &dashboard); err != nil {
		return nil, err
	}
	return &dashboard, nil
}

// setDashboardDefaultBody always carries isDefault: the API refuses a body without it.
type setDashboardDefaultBody struct {
	WorkspaceID string `json:"workspaceId"`
	IsDefault   bool   `json:"isDefault"`
}

// SetDashboardDefault makes a dashboard the workspace's only default, or with isDefault false
// clears it when it is the default, leaving the workspace without one. WorkspaceID falls back to
// the client's default workspace.
func (c *Client) SetDashboardDefault(ctx context.Context, workspaceID, id string, isDefault bool, opts ...RequestOption) (*Dashboard, error) {
	ws, err := c.requireWorkspace(workspaceID)
	if err != nil {
		return nil, err
	}
	body := setDashboardDefaultBody{WorkspaceID: ws, IsDefault: isDefault}
	req, err := c.newRequest(ctx, http.MethodPut, "/v1/dashboards/"+url.PathEscape(id)+"/default", &body)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)

	var dashboard Dashboard
	if err := c.do(req, &dashboard); err != nil {
		return nil, err
	}
	return &dashboard, nil
}

func widgetPath(dashboardID, widgetID string) string {
	return "/v1/dashboards/" + url.PathEscape(dashboardID) + "/widgets/" + url.PathEscape(widgetID)
}

// GetDashboardWidget returns one widget of a dashboard
func (c *Client) GetDashboardWidget(ctx context.Context, workspaceID, dashboardID, widgetID string) (*Widget, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, widgetPath(dashboardID, widgetID), workspaceID, nil)
	if err != nil {
		return nil, err
	}

	var widget Widget
	if err := c.do(req, &widget); err != nil {
		return nil, err
	}
	return &widget, nil
}

// GetDashboardWidgetData reads a report widget's numbers as its dashboard shows them: the widget's
// report through the dashboard's saved filter and over the dashboard's range, unless the widget sets
// its own. A text widget is refused with a validation error. It needs viewDashboards and viewCosts,
// and viewCostReports too for a widget whose report charts a business metric.
func (c *Client) GetDashboardWidgetData(ctx context.Context, workspaceID, dashboardID, widgetID string) (*CostReportData, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, widgetPath(dashboardID, widgetID)+"/data", workspaceID, nil)
	if err != nil {
		return nil, err
	}

	var data CostReportData
	if err := c.do(req, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// CreateDashboardWidgetInput adds a widget to a dashboard. A report widget (Type empty or
// WidgetTypeCostReport) names CostReportID and may set Display, which defaults to chart; a text
// widget (WidgetTypeText) sets Content, at most 10,000 characters, and neither of the others; a
// budget widget (WidgetTypeBudget) names BudgetID alone.
type CreateDashboardWidgetInput struct {
	Type         string         `json:"type,omitempty"`
	CostReportID *string        `json:"costReportId,omitempty"`
	BudgetID     *string        `json:"budgetId,omitempty"`
	Display      *string        `json:"display,omitempty"`
	Content      *string        `json:"content,omitempty"`
	Title        string         `json:"title"`
	Position     WidgetPosition `json:"position"`
	// Options are a report widget's own settings; nil on a text widget.
	Options *WidgetOptions `json:"options,omitempty"`
}

// CreateDashboardWidget adds a widget to a dashboard and returns it as stored
func (c *Client) CreateDashboardWidget(
	ctx context.Context, workspaceID, dashboardID string, input *CreateDashboardWidgetInput,
) (*Widget, error) {
	ws, err := c.requireWorkspace(workspaceID)
	if err != nil {
		return nil, err
	}
	req, err := c.newWorkspaceRequest(ctx, http.MethodPost, "/v1/dashboards/"+url.PathEscape(dashboardID)+"/widgets", ws, input)
	if err != nil {
		return nil, err
	}
	req.Header.Set(idempotencyKeyHeader, newIdempotencyKey())

	var created createdRef
	if err := c.do(req, &created); err != nil {
		return nil, err
	}
	return readCreated(created.ID, func() (*Widget, error) {
		return c.GetDashboardWidget(ctx, ws, dashboardID, created.ID)
	})
}

// UpdateDashboardWidgetInput changes a widget; unset fields are left as they are. Display is a
// report widget's and Content a text widget's; the type and the report cannot change, so a
// different report is a new widget.
type UpdateDashboardWidgetInput struct {
	Title    *string         `json:"title,omitempty"`
	Display  *string         `json:"display,omitempty"`
	Content  *string         `json:"content,omitempty"`
	Position *WidgetPosition `json:"position,omitempty"`
	// Options set a report widget's own settings, each member set replacing the widget's.
	Options *WidgetOptions `json:"options,omitempty"`
}

// UpdateDashboardWidget updates a widget of a dashboard
func (c *Client) UpdateDashboardWidget(
	ctx context.Context, workspaceID, dashboardID, widgetID string, input *UpdateDashboardWidgetInput, opts ...RequestOption,
) (*Widget, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodPut, widgetPath(dashboardID, widgetID), workspaceID, input)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)

	var widget Widget
	if err := c.do(req, &widget); err != nil {
		return nil, err
	}
	return &widget, nil
}

// DeleteDashboardWidget removes a widget from a dashboard
func (c *Client) DeleteDashboardWidget(ctx context.Context, workspaceID, dashboardID, widgetID string, opts ...RequestOption) error {
	req, err := c.newWorkspaceRequest(ctx, http.MethodDelete, widgetPath(dashboardID, widgetID), workspaceID, nil)
	if err != nil {
		return err
	}
	applyOptions(req, opts)
	return c.do(req, nil)
}

// DashboardVersion is a saved state of a dashboard. Every change to a dashboard or its widgets
// records one; one author's changes within ten minutes of the version's first are one version.
type DashboardVersion struct {
	ID string `json:"id"`
	// Name is the name someone gave the version in the console; nil when unnamed.
	Name *string `json:"name,omitempty"`
	// AuthorName is who made its changes; nil when unknown or their account is gone.
	AuthorName  *string   `json:"authorName,omitempty"`
	SavedAt     time.Time `json:"savedAt"`
	Title       string    `json:"title"`
	WidgetCount int       `json:"widgetCount"`
}

// DashboardVersionsListResponse is the response for listing a dashboard's versions
type DashboardVersionsListResponse = ListResponse[DashboardVersion]

// ListDashboardVersions returns a page of a dashboard's versions, newest first; a dashboard keeps
// its newest 50.
func (c *Client) ListDashboardVersions(ctx context.Context, workspaceID, dashboardID string, opts *PageOptions) (*DashboardVersionsListResponse, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/dashboards/"+url.PathEscape(dashboardID)+"/versions", workspaceID, nil)
	if err != nil {
		return nil, err
	}
	opts.apply(req)

	var resp DashboardVersionsListResponse
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// DashboardRestored is the dashboard a restore left and the titles of the version's widgets it
// left out because their report was deleted.
type DashboardRestored struct {
	Dashboard      Dashboard `json:"dashboard"`
	SkippedWidgets []string  `json:"skippedWidgets"`
}

type restoreDashboardVersionBody struct {
	WorkspaceID string `json:"workspaceId"`
}

// RestoreDashboardVersion puts the dashboard back as the version holds it: its title, range, saved
// filter and widgets. The restore is recorded as the newest version. WorkspaceID falls back to the
// client's default workspace.
func (c *Client) RestoreDashboardVersion(ctx context.Context, workspaceID, dashboardID, versionID string) (*DashboardRestored, error) {
	ws, err := c.requireWorkspace(workspaceID)
	if err != nil {
		return nil, err
	}
	body := restoreDashboardVersionBody{WorkspaceID: ws}
	path := "/v1/dashboards/" + url.PathEscape(dashboardID) + "/versions/" + url.PathEscape(versionID) + "/restore"
	req, err := c.newRequest(ctx, http.MethodPost, path, &body)
	if err != nil {
		return nil, err
	}

	var restored DashboardRestored
	if err := c.do(req, &restored); err != nil {
		return nil, err
	}
	return &restored, nil
}
