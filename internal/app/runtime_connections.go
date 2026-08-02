package app

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tuoro/kdae-panel/internal/runtimeapi"
)

const maxRuntimeConnectionQueryRunes = 128

func registerRuntimeConnectionRoutes(router *http.ServeMux, service RuntimeConnectionService) {
	router.HandleFunc("GET /api/v1/runtime/connections", func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-store")
		if service == nil {
			writeAPIError(writer, http.StatusServiceUnavailable, "runtime_connections_unavailable", "dae 活动连接接口不可用")
			return
		}
		values, err := url.ParseQuery(request.URL.RawQuery)
		if err != nil {
			writeAPIError(writer, http.StatusBadRequest, "invalid_runtime_connections_query", "活动连接查询参数无效")
			return
		}
		query, err := parseRuntimeConnectionQuery(values)
		if err != nil {
			writeAPIError(writer, http.StatusBadRequest, "invalid_runtime_connections_query", err.Error())
			return
		}
		page, err := service.Connections(request.Context(), query)
		if err != nil {
			if errors.Is(err, runtimeapi.ErrUnavailable) {
				writeAPIError(writer, http.StatusServiceUnavailable, "runtime_connections_unavailable", "dae 活动连接接口不可用")
				return
			}
			writeAPIError(writer, http.StatusBadGateway, "runtime_connections_invalid_response", "dae 活动连接数据无效")
			return
		}
		writeJSON(writer, http.StatusOK, page)
	})
}

func parseRuntimeConnectionQuery(values url.Values) (runtimeapi.Query, error) {
	for key, entries := range values {
		switch key {
		case "limit", "offset", "protocol", "q":
		default:
			return runtimeapi.Query{}, fmt.Errorf("不支持查询参数 %q", key)
		}
		if len(entries) != 1 {
			return runtimeapi.Query{}, fmt.Errorf("查询参数 %q 只能出现一次", key)
		}
	}

	query := runtimeapi.Query{Limit: 200}
	if entries, exists := values["limit"]; exists {
		limit, err := strconv.Atoi(entries[0])
		if err != nil || limit < 0 || limit > 500 {
			return runtimeapi.Query{}, fmt.Errorf("limit 必须是 0 到 500 之间的整数")
		}
		query.Limit = limit
	}
	if entries, exists := values["offset"]; exists {
		offset, err := strconv.Atoi(entries[0])
		if err != nil || offset < 0 {
			return runtimeapi.Query{}, fmt.Errorf("offset 必须是非负整数")
		}
		query.Offset = offset
	}
	if entries, exists := values["protocol"]; exists {
		query.Protocol = strings.ToLower(strings.TrimSpace(entries[0]))
		if query.Protocol != "" && query.Protocol != "tcp" && query.Protocol != "udp" {
			return runtimeapi.Query{}, fmt.Errorf("protocol 只能是 tcp 或 udp")
		}
	}
	if entries, exists := values["q"]; exists {
		query.Q = strings.TrimSpace(entries[0])
		if !utf8.ValidString(query.Q) || utf8.RuneCountInString(query.Q) > maxRuntimeConnectionQueryRunes {
			return runtimeapi.Query{}, fmt.Errorf("q 最多允许 %d 个字符", maxRuntimeConnectionQueryRunes)
		}
	}
	return query, nil
}
