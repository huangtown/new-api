package controller

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
)

var performanceShowcaseMetricIDs = []string{
	"requests",
	"success-rate",
	"ttft",
	"cache-hit-rate",
	"cache-token-hit-rate",
}

const performanceShowcaseVisibilityOption = "PerformanceShowcaseVisibility"

type performanceShowcaseVisibility struct {
	Groups  []string `json:"visible_groups"`
	Metrics []string `json:"visible_metrics"`
}

func getPerformanceShowcaseVisibility() performanceShowcaseVisibility {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[performanceShowcaseVisibilityOption]
	common.OptionMapRWMutex.RUnlock()
	if strings.TrimSpace(raw) == "" {
		return performanceShowcaseVisibility{}
	}

	var visibility performanceShowcaseVisibility
	if err := common.Unmarshal([]byte(raw), &visibility); err != nil {
		return performanceShowcaseVisibility{}
	}
	return visibility
}

func normalizeStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func filterConfiguredValues(values, configured []string) []string {
	if configured == nil {
		return values
	}
	allowed := make(map[string]struct{}, len(configured))
	for _, value := range configured {
		allowed[value] = struct{}{}
	}
	filtered := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := allowed[value]; ok {
			filtered = append(filtered, value)
		}
	}
	return filtered
}

func intersectValues(values, allowed []string) []string {
	set := make(map[string]struct{}, len(allowed))
	for _, value := range allowed {
		set[value] = struct{}{}
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := set[value]; ok {
			result = append(result, value)
		}
	}
	return result
}

func valuesInList(values, allowed []string) bool {
	for _, value := range values {
		if !slices.Contains(allowed, value) {
			return false
		}
	}
	return true
}

func usablePerfMetricGroups(c *gin.Context) []string {
	userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	usableGroups := service.GetUserUsableGroups(userGroup)
	// A non-nil empty list restricts the metrics query to zero groups.
	groups := make([]string, 0, len(usableGroups))
	for group := range usableGroups {
		if group == "auto" || ratio_setting.ContainsGroupRatio(group) {
			groups = append(groups, group)
		}
	}
	return groups
}

func GetPerfMetricsSummary(c *gin.Context) {
	getPerfMetricsSummary(c, usablePerfMetricGroups(c))
}

func GetPerformanceShowcase(c *gin.Context) {
	hours := 24
	if rawHours := c.Query("hours"); rawHours != "" {
		if parsed, err := strconv.Atoi(rawHours); err == nil {
			hours = parsed
		}
	}

	availableGroups, canManageFilters := performanceShowcaseGroups(c)
	slices.Sort(availableGroups)
	visibility := getPerformanceShowcaseVisibility()
	visibleGroups := filterConfiguredValues(availableGroups, visibility.Groups)
	selectedGroups := visibleGroups
	if canManageFilters {
		if rawGroups, present := c.Request.URL.Query()["group"]; present {
			allowed := make(map[string]struct{}, len(availableGroups))
			for _, group := range availableGroups {
				allowed[group] = struct{}{}
			}
			selectedGroups = make([]string, 0, len(rawGroups))
			seen := make(map[string]struct{}, len(rawGroups))
			for _, rawGroup := range rawGroups {
				group := strings.TrimSpace(rawGroup)
				if _, ok := allowed[group]; !ok {
					continue
				}
				if _, ok := seen[group]; ok {
					continue
				}
				seen[group] = struct{}{}
				selectedGroups = append(selectedGroups, group)
			}
		}
	}
	visibleMetrics := filterConfiguredValues(performanceShowcaseMetricIDs, visibility.Metrics)
	if canManageFilters {
		if rawMetrics, present := c.Request.URL.Query()["metric"]; present {
			visibleMetrics = intersectValues(normalizeStrings(rawMetrics), performanceShowcaseMetricIDs)
		}
	}

	result, err := perfmetrics.QueryGroupSummary(hours, selectedGroups)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, err)
		return
	}
	if !canManageFilters {
		availableGroups = visibleGroups
	}
	rows := make([]map[string]any, 0, len(result.Groups))
	for _, group := range result.Groups {
		row := map[string]any{"group": group.Group}
		for _, metric := range visibleMetrics {
			switch metric {
			case "requests":
				row["request_count"] = group.RequestCount
			case "success-rate":
				row["success_rate"] = group.SuccessRate
			case "ttft":
				row["avg_ttft_ms"] = group.AvgTtftMs
			case "cache-hit-rate":
				row["cache_request_count"] = group.CacheRequestCount
				row["cache_hit_count"] = group.CacheHitCount
				row["cache_hit_rate"] = group.CacheHitRate
			case "cache-token-hit-rate":
				row["cache_token_input_tokens"] = group.CacheTokenInputTokens
				row["cache_token_read_tokens"] = group.CacheTokenReadTokens
				row["cache_token_hit_rate"] = group.CacheTokenHitRate
			}
		}
		rows = append(rows, row)
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"window_start":       result.WindowStart,
			"window_end":         result.WindowEnd,
			"available_groups":   availableGroups,
			"visible_groups":     visibleGroups,
			"available_metrics":  performanceShowcaseMetricIDs,
			"visible_metrics":    visibleMetrics,
			"can_manage_filters": canManageFilters,
			"groups":             rows,
		},
	})
}

func UpdatePerformanceShowcaseVisibility(c *gin.Context) {
	var visibility performanceShowcaseVisibility
	if err := common.DecodeJson(c.Request.Body, &visibility); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
		return
	}
	visibility.Groups = normalizeStrings(visibility.Groups)
	visibility.Metrics = normalizeStrings(visibility.Metrics)
	availableGroups := append(lo.Keys(ratio_setting.GetGroupRatioCopy()), "auto")
	if !valuesInList(visibility.Groups, availableGroups) || !valuesInList(visibility.Metrics, performanceShowcaseMetricIDs) {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid performance showcase visibility settings"))
		return
	}
	encoded, err := common.Marshal(visibility)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, err)
		return
	}
	if err := model.UpdateOptionsBulk(map[string]string{performanceShowcaseVisibilityOption: string(encoded)}); err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, err)
		return
	}
	common.ApiSuccessT(c, "Performance display settings saved", nil)
}

func performanceShowcaseGroups(c *gin.Context) ([]string, bool) {
	if c.GetInt("role") >= common.RoleAdminUser {
		return append(lo.Keys(ratio_setting.GetGroupRatioCopy()), "auto"), true
	}
	return usablePerfMetricGroups(c), false
}

func GetDashboardPerfMetricsSummary(c *gin.Context) {
	getPerfMetricsSummary(c, append(lo.Keys(ratio_setting.GetGroupRatioCopy()), "auto"))
}

func getPerfMetricsSummary(c *gin.Context, groups []string) {
	hours := 24
	if rawHours := c.Query("hours"); rawHours != "" {
		if parsed, err := strconv.Atoi(rawHours); err == nil {
			hours = parsed
		}
	}

	recentModels := c.QueryArray("recent_model")
	if len(recentModels) > perfmetrics.MaxRecentModels {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
		return
	}
	result, err := perfmetrics.QuerySummaryAll(hours, groups, recentModels...)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    result,
	})
}

func GetPerfMetrics(c *gin.Context) {
	modelName := c.Query("model")
	if modelName == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "model is required",
		})
		return
	}

	hours := 24
	if rawHours := c.Query("hours"); rawHours != "" {
		if parsed, err := strconv.Atoi(rawHours); err == nil {
			hours = parsed
		}
	}

	result, err := perfmetrics.Query(perfmetrics.QueryParams{
		Model:         modelName,
		Group:         c.Query("group"),
		Hours:         hours,
		AllowedGroups: usablePerfMetricGroups(c),
	})
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    result,
	})
}
