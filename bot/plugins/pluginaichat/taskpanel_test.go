package pluginaichat

import (
	"context"
	"testing"
	"time"

	"github.com/jeanhua/AniaBot/common/plugininfo"
)

// TestAgentTasksExcludesLegacyTurnRows 面板后台任务数据源不再返回历史 turn 行：
// 普通回合的完整过程在 Query 日志里，这类旧记录不应出现在面板（也不占 limit）。
func TestAgentTasksExcludesLegacyTurnRows(t *testing.T) {
	store, db := newTaskTestStore(t)
	p := &AIChatPlugin{taskStore: store, historyDB: db}
	ctx := context.Background()
	base := time.Now().Unix()

	turn := taskFixture("g:1", base)
	turn.Kind = taskKindTurn
	turn.Title = "历史回合"
	if err := store.Create(ctx, turn); err != nil {
		t.Fatalf("Create turn: %v", err)
	}
	sub := taskFixture("g:1", base+1)
	sub.Kind = taskKindSubagent
	sub.Title = "后台子代理"
	if err := store.Create(ctx, sub); err != nil {
		t.Fatalf("Create subagent: %v", err)
	}

	got := p.AgentTasks(10)
	if len(got) != 1 {
		t.Fatalf("面板任务数 = %d, want 1（turn 行应被排除）: %+v", len(got), got)
	}
	if got[0].Kind != taskKindSubagent || got[0].Title != "后台子代理" {
		t.Fatalf("返回了错误的任务: %+v", got[0])
	}

	// limit 作用在过滤后的结果上：只有 1 条真实后台任务
	if got := p.AgentTasks(1); len(got) != 1 || got[0].Kind != taskKindSubagent {
		t.Fatalf("limit=1 结果异常: %+v", got)
	}
}

// TestAgentTaskDetail 列表只返回轻量字段，任务指令 / 结果 / 错误 / Meta 由
// AgentTaskDetail 按 ID 单独读取（避免列表接口一次传输上百条大文本）；
// 历史 turn 行与不存在的任务返回 ok=false，与列表口径一致。
func TestAgentTaskDetail(t *testing.T) {
	store, db := newTaskTestStore(t)
	p := &AIChatPlugin{taskStore: store, historyDB: db}
	ctx := context.Background()
	base := time.Now().Unix()

	sub := taskFixture("g:1", base)
	sub.Kind = taskKindSubagent
	sub.Title = "后台子代理"
	sub.Error = "工具调用失败"
	if err := store.Create(ctx, sub); err != nil {
		t.Fatalf("Create subagent: %v", err)
	}

	views := p.AgentTasks(10)
	if len(views) != 1 {
		t.Fatalf("面板任务数 = %d, want 1: %+v", len(views), views)
	}
	if views[0].Prompt != "" || views[0].Result != "" || views[0].Error != "" || views[0].Meta != "" {
		t.Fatalf("列表不应返回大字段: %+v", views[0])
	}
	if !views[0].HasError {
		t.Fatalf("列表应标记存在错误: %+v", views[0])
	}

	full, ok := p.AgentTaskDetail(sub.ID)
	if !ok {
		t.Fatalf("详情查询未命中任务 %s", sub.ID)
	}
	if full.Prompt != sub.Prompt || full.Result != sub.Result || full.Error != sub.Error || full.Meta != sub.Meta {
		t.Fatalf("详情字段不符:\n got %+v\nwant %+v", full, *sub)
	}
	if !full.HasError {
		t.Fatalf("详情也应标记存在错误: %+v", full)
	}

	if _, ok := p.AgentTaskDetail("t-missing"); ok {
		t.Fatal("不存在的任务不应返回 ok=true")
	}
	if _, ok := p.AgentTaskDetail("  "); ok {
		t.Fatal("空任务 ID 不应返回 ok=true")
	}

	turn := taskFixture("g:1", base+1)
	turn.Kind = taskKindTurn
	if err := store.Create(ctx, turn); err != nil {
		t.Fatalf("Create turn: %v", err)
	}
	if _, ok := p.AgentTaskDetail(turn.ID); ok {
		t.Fatal("历史 turn 行不应返回详情")
	}
}

// TestAgentTasksKeywordExportAndClear 导出与清除只按列表可见的标题/ID/会话键
// 匹配关键词：仅指令命中的任务保留，命中的运行中/排队/等待任务仍不可清除。
func TestAgentTasksKeywordExportAndClear(t *testing.T) {
	store, db := newTaskTestStore(t)
	p := &AIChatPlugin{taskStore: store, historyDB: db}
	ctx := context.Background()
	const base = int64(1_700_000_000)
	cases := []struct {
		id      string
		title   string
		session string
		prompt  string
		status  string
		matched bool
		removed bool
	}{
		{"t-prompt-only", "隐藏指令", "g:1", "needle 只出现在指令中", taskStatusCompleted, false, false},
		{"t-title", "Needle 调研", "g:1", "完整任务指令", taskStatusCompleted, true, true},
		{"t-needle-id", "失败任务", "g:1", "完整任务指令", taskStatusFailed, true, true},
		{"t-session", "已取消任务", "g:needle", "完整任务指令", taskStatusCancelled, true, true},
		{"t-running", "needle 运行中", "g:1", "完整任务指令", taskStatusRunning, true, false},
		{"t-queued", "needle 排队中", "g:1", "完整任务指令", taskStatusQueued, true, false},
		{"t-waiting", "needle 等待中", "g:1", "完整任务指令", taskStatusWaiting, true, false},
	}
	for i, c := range cases {
		task := taskFixture(c.session, base+int64(i))
		task.ID = c.id
		task.Title = c.title
		task.Prompt = c.prompt
		task.Status = c.status
		if c.removed || c.status == taskStatusCompleted {
			task.FinishedAt = base + 100
		}
		if err := store.Create(ctx, task); err != nil {
			t.Fatalf("Create %s: %v", c.id, err)
		}
	}

	// 列表仍是轻量行，不为关键词筛选重新返回任务指令。
	list := p.AgentTasks(100)
	if len(list) != len(cases) {
		t.Fatalf("列表行数 = %d, want %d", len(list), len(cases))
	}
	for _, task := range list {
		if task.Prompt != "" {
			t.Fatalf("列表不应返回任务指令: %+v", task)
		}
	}

	filter := plugininfo.AgentTaskFilter{Keyword: " NEEDLE "}
	exported := p.AgentTasksExport(filter)
	seen := make(map[string]bool, len(exported))
	for _, task := range exported {
		seen[task.ID] = true
		if task.Prompt != "完整任务指令" {
			t.Fatalf("导出仍应保留完整任务指令: %+v", task)
		}
	}
	if len(exported) != len(cases)-1 {
		t.Fatalf("导出行数 = %d, want %d", len(exported), len(cases)-1)
	}
	for _, c := range cases {
		if seen[c.id] != c.matched {
			t.Errorf("%s 导出命中 = %v, want %v", c.id, seen[c.id], c.matched)
		}
	}

	if removed := p.AgentTasksClear(filter); removed != 3 {
		t.Fatalf("清除行数 = %d, want 3", removed)
	}
	for _, c := range cases {
		_, exists, err := store.Get(ctx, c.id)
		if err != nil {
			t.Fatalf("Get %s: %v", c.id, err)
		}
		if exists == c.removed {
			t.Errorf("%s 清除后存在 = %v, want %v", c.id, exists, !c.removed)
		}
	}
}
