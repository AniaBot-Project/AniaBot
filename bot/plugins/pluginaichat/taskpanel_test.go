package pluginaichat

import (
	"context"
	"testing"
	"time"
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
