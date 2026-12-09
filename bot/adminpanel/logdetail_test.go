package adminpanel

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jeanhua/AniaBot/bot/component/querylog"
	"github.com/jeanhua/AniaBot/bot/component/tasklog"
)

// TestQueryLogsListUsesSummaries 列表接口优先使用轻量摘要数据源：分页参数
// 透传、多取一条判断 has_more，且响应中不含工具明细 / 回复等大字段。
func TestQueryLogsListUsesSummaries(t *testing.T) {
	var got querylog.Filter
	fullCalled := false
	s := &Server{opt: Options{
		Logger: slog.Default(),
		QueryLogs: func(querylog.Filter) []querylog.Entry {
			fullCalled = true
			return nil
		},
		QueryLogSummaries: func(f querylog.Filter) []querylog.Summary {
			got = f
			return []querylog.Summary{
				{ID: "2", Time: time.Now(), ChatType: "group", TargetID: "100", Query: "新", Status: querylog.StatusSuccess, ToolCallsTotal: 3},
				{ID: "1", Time: time.Now(), ChatType: "group", TargetID: "100", Query: "旧", Status: querylog.StatusSuccess},
			}
		},
	}}
	rec := httptest.NewRecorder()
	s.handleQueryLogs(rec, httptest.NewRequest("GET", "/api/querylogs?limit=1&chat_type=group", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if fullCalled {
		t.Fatal("有摘要数据源时不应再拉取完整记录")
	}
	if got.Limit != 2 || got.ChatType != "group" {
		t.Fatalf("筛选 / 分页条件未透传: %+v", got)
	}
	var out struct {
		Items   []map[string]any `json:"items"`
		HasMore bool             `json:"has_more"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if !out.HasMore || len(out.Items) != 1 {
		t.Fatalf("分页结果异常: %+v", out)
	}
	if out.Items[0]["tool_calls_total"] != float64(3) {
		t.Fatalf("摘要应包含工具调用总数: %+v", out.Items[0])
	}
	for _, key := range []string{"tool_calls", "reply", "note", "error"} {
		if _, ok := out.Items[0][key]; ok {
			t.Fatalf("摘要列表不应输出 %q: %+v", key, out.Items[0])
		}
	}
}

// TestQueryLogsDetail 单条详情接口：命中返回完整记录；不存在 / 无数据源 404；
// 空 ID 400。
func TestQueryLogsDetail(t *testing.T) {
	var gotID string
	entry := querylog.Entry{
		ID: "1x", ChatType: "group", TargetID: "100", Query: "你好", Status: querylog.StatusSuccess,
		Reply: "回复全文",
		ToolCalls: []querylog.ToolCallRecord{
			{Name: "bash", Arguments: "ls", Result: "完整结果"},
		},
	}
	s := &Server{opt: Options{
		QueryLogDetail: func(id string) (querylog.Entry, bool) {
			gotID = id
			if id == entry.ID {
				return entry, true
			}
			return querylog.Entry{}, false
		},
	}}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/querylogs/1x", nil)
	req.SetPathValue("id", "1x")
	s.handleQueryLogDetail(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("详情 status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if gotID != "1x" {
		t.Fatalf("详情数据源收到 ID = %q", gotID)
	}
	var out querylog.Entry
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("解析详情失败: %v", err)
	}
	if out.Reply != "回复全文" || len(out.ToolCalls) != 1 || out.ToolCalls[0].Result != "完整结果" {
		t.Fatalf("详情字段异常: %+v", out)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/querylogs/missing", nil)
	req.SetPathValue("id", "missing")
	s.handleQueryLogDetail(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("缺失日志 status = %d, want 404", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/querylogs/", nil)
	req.SetPathValue("id", "  ")
	s.handleQueryLogDetail(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("空 ID status = %d, want 400", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/querylogs/1x", nil)
	req.SetPathValue("id", "1x")
	(&Server{opt: Options{}}).handleQueryLogDetail(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("无数据源 status = %d, want 404", rec.Code)
	}
}

// TestTaskLogsListUsesSummaries 定时任务执行日志列表同样优先使用轻量摘要。
func TestTaskLogsListUsesSummaries(t *testing.T) {
	var got tasklog.Filter
	fullCalled := false
	s := &Server{opt: Options{
		Logger: slog.Default(),
		TaskLogs: func(tasklog.Filter) []tasklog.Entry {
			fullCalled = true
			return nil
		},
		TaskLogSummaries: func(f tasklog.Filter) []tasklog.Summary {
			got = f
			return []tasklog.Summary{{
				ID: "2", TaskID: "t1", TaskTitle: "巡检", TargetType: "group", TargetID: "100",
				TriggerTime: time.Now(), Status: tasklog.StatusSuccess, ToolCallsTotal: 2,
				Error: "出错了",
			}}
		},
	}}
	rec := httptest.NewRecorder()
	s.handleTaskLogs(rec, httptest.NewRequest("GET", "/api/tasklogs?limit=1&target_type=group", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if fullCalled {
		t.Fatal("有摘要数据源时不应再拉取完整记录")
	}
	if got.Limit != 2 || got.TargetType != "group" {
		t.Fatalf("筛选 / 分页条件未透传: %+v", got)
	}
	var out struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if len(out.Items) != 1 || out.Items[0]["tool_calls_total"] != float64(2) {
		t.Fatalf("摘要字段异常: %+v", out.Items)
	}
	for _, key := range []string{"trigger_content", "tool_calls", "reply", "skip_reason", "finished_at"} {
		if _, ok := out.Items[0][key]; ok {
			t.Fatalf("摘要列表不应输出 %q: %+v", key, out.Items[0])
		}
	}
}

// TestTaskLogsDetail 单条执行日志详情：命中返回完整记录；不存在 404。
func TestTaskLogsDetail(t *testing.T) {
	entry := tasklog.Entry{
		ID: "2y", TaskID: "t1", TaskTitle: "巡检", TargetType: "group", TargetID: "100",
		TriggerTime: time.Now(), Status: tasklog.StatusSuccess, DurationMs: 12,
		TriggerContent: "触发全文", Reply: "回复全文",
		ToolCalls: []tasklog.ToolCallRecord{{Name: "bash", Result: "完整结果"}},
	}
	s := &Server{opt: Options{
		TaskLogDetail: func(id string) (tasklog.Entry, bool) {
			if id == entry.ID {
				return entry, true
			}
			return tasklog.Entry{}, false
		},
	}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/tasklogs/2y", nil)
	req.SetPathValue("id", "2y")
	s.handleTaskLogDetail(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("详情 status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var out tasklog.Entry
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("解析详情失败: %v", err)
	}
	if out.TriggerContent != "触发全文" || out.Reply != "回复全文" || len(out.ToolCalls) != 1 {
		t.Fatalf("详情字段异常: %+v", out)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/tasklogs/missing", nil)
	req.SetPathValue("id", "missing")
	s.handleTaskLogDetail(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("缺失日志 status = %d, want 404", rec.Code)
	}
}
