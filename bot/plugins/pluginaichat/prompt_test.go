package pluginaichat

import (
	"strings"
	"testing"

	"github.com/jeanhua/AniaBot/bot/adapter/luckylilia"
	"github.com/jeanhua/AniaBot/bot/adapter/napcat"
	"github.com/jeanhua/AniaBot/common/adapter"
	"github.com/jeanhua/AniaBot/common/bot"
	"github.com/jeanhua/AniaBot/common/model/message"
)

// TestGuidePromptOrder 固定指引按「长期记忆 → 知识库 → 任务编排 → 消息拆分 →
// @ 指引」排列，且全部排在【当前对话场景】之前（易变内容放最后）。
func TestGuidePromptOrder(t *testing.T) {
	p := &AIChatPlugin{memoryManager: &memoryManager{}, knowledgeManager: &knowledgeManager{}}
	guide := p.buildGuidePrompt(guideOptions{orchestration: true, reply: true, at: true})
	scene := p.buildScenePrompt(nil, message.FromUint64(1), true)
	full := guide + scene

	order := []string{
		"【长期记忆】",
		"【知识库】",
		"【任务编排与时间预算】",
		"【消息拆分】",
		"【@ 指引】",
		"【当前对话场景】",
	}
	last := -1
	for _, marker := range order {
		idx := strings.Index(full, marker)
		if idx < 0 {
			t.Fatalf("缺少段落 %s\n%s", marker, full)
		}
		if idx < last {
			t.Fatalf("段落 %s 顺序错误（应在上一段之后）\n%s", marker, full)
		}
		last = idx
	}
	if !strings.HasPrefix(scene, "\n\n【当前对话场景】") {
		t.Fatalf("场景描述应只包含【当前对话场景】开头，got %q", scene)
	}
}

// TestGuidePromptTrimsBySession 按会话类型裁剪：子代理只保留记忆/知识库能力
// 指引；面板试聊/不发送回复的会话不注入 @ 指引；私聊不注入 @ 指引。
func TestGuidePromptTrimsBySession(t *testing.T) {
	p := &AIChatPlugin{memoryManager: &memoryManager{}, knowledgeManager: &knowledgeManager{}}

	sub := p.buildGuidePrompt(guideOptions{})
	if !strings.Contains(sub, "【长期记忆】") || !strings.Contains(sub, "【知识库】") {
		t.Fatalf("子代理应保留能力指引: %q", sub)
	}
	for _, notWant := range []string{"【任务编排与时间预算】", "【消息拆分】", "【@ 指引】"} {
		if strings.Contains(sub, notWant) {
			t.Fatalf("子代理不应注入 %s: %q", notWant, sub)
		}
	}

	console := p.buildGuidePrompt(guideOptions{reply: true})
	if !strings.Contains(console, "【消息拆分】") || strings.Contains(console, "【@ 指引】") {
		t.Fatalf("面板试聊应注入拆分、不注入 @ 指引: %q", console)
	}

	if opts := p.mainGuideOptions(nil, false); opts.at {
		t.Fatal("私聊主会话不应注入 @ 指引")
	}
	if opts := p.mainGuideOptions(nil, true); !opts.at {
		t.Fatal("群聊主会话（平台不支持流式）应注入 @ 指引")
	}
}

// TestMainGuideOptionsStreamCapability 使用真实 QQ 包装器验证：公共外观底座即使
// 暴露流式接口，OneBot 群聊仍须保留 @ 指引；真正支持流式的平台才移除该指引。
func TestMainGuideOptionsStreamCapability(t *testing.T) {
	streamBase := &streamBot{recordBot: &recordBot{}, sender: &fakeStreamSender{ok: true}}
	for _, tt := range []struct {
		name    string
		b       bot.Bot
		enabled bool
		group   bool
		wantAt  bool
	}{
		{name: "NapCat 流式开关开启", b: adapter.WrapBot(streamBase, napcat.NewNapcatWebSocketAdapter()), enabled: true, group: true, wantAt: true},
		{name: "Luckylilia 流式开关开启", b: adapter.WrapBot(streamBase, luckylilia.NewLuckyliliaWebSocketAdapter()), enabled: true, group: true, wantAt: true},
		{name: "平台无流式接口", b: &recordBot{}, enabled: true, group: true, wantAt: true},
		{name: "无平台外观", enabled: true, group: true, wantAt: true},
		{name: "平台支持流式", b: streamBase, enabled: true, group: true},
		{name: "流式开关关闭", b: streamBase, group: true, wantAt: true},
		{name: "私聊", b: &recordBot{}, enabled: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := &AIChatPlugin{}
			p.cfg.Stream.Enable = tt.enabled
			opts := p.mainGuideOptions(tt.b, tt.group)
			if opts.at != tt.wantAt {
				t.Fatalf("@ 指引开关 = %v，期望 %v", opts.at, tt.wantAt)
			}
			if got := strings.Contains(p.buildGuidePrompt(opts), "【@ 指引】"); got != tt.wantAt {
				t.Fatalf("提示词包含 @ 指引 = %v，期望 %v", got, tt.wantAt)
			}
		})
	}
	if streamBase.sender.created != 0 {
		t.Fatal("探测能力不能发送流式消息")
	}
}

// TestDefaultPromptDropsStaticSplitGuide 拆分与 @ 约定已改为按会话动态注入，
// 默认提示词不再重复写 |||，避免与动态块冲突或冗余。
func TestDefaultPromptDropsStaticSplitGuide(t *testing.T) {
	if strings.Contains(defaultPrompt, "|||") {
		t.Fatal("defaultPrompt 不应再包含 |||（由 buildGuidePrompt 动态注入）")
	}
}
