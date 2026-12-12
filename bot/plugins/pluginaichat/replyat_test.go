package pluginaichat

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/jeanhua/AniaBot/bot/component/aichat"
	"github.com/jeanhua/AniaBot/common/model/message"
	"github.com/jeanhua/AniaBot/common/msgchain"
)

// atRecordBot 记录每次群聊发送的完整消息段（含 @ 段的目标 ID）。
type atRecordBot struct {
	recordBot
	mu     sync.Mutex
	chains [][]message.OB11Segment
}

func (b *atRecordBot) SendGroupMsg(_ message.QID, chain msgchain.GroupChain) (message.QID, bool) {
	b.mu.Lock()
	b.chains = append(b.chains, append([]message.OB11Segment{}, chain.GetGroupMsg()...))
	b.mu.Unlock()
	return "1", true
}

// atTargets 返回所有群聊发送中 @ 段的目标 ID（按发送顺序）。
func (b *atRecordBot) atTargets() []message.QID {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []message.QID
	for _, chain := range b.chains {
		for _, s := range chain {
			if s.Type != "at" {
				continue
			}
			if qq, ok := s.Data["qq"].(string); ok {
				out = append(out, message.FromString(qq))
			}
		}
	}
	return out
}

// TestSplitReplyAt 验证 [at:id:…] 占位符解析：普通文本原样、多个占位符、
// 裸数字 QQ ID 规范化、代码围栏内不解析、非法 ID（@全体成员/含空白）不解析。
func TestSplitReplyAt(t *testing.T) {
	t.Run("无占位符", func(t *testing.T) {
		parts := splitReplyAt("你好\n世界")
		if len(parts) != 1 || parts[0].Text != "你好\n世界" || parts[0].At != "" {
			t.Fatalf("应原样单段, got %+v", parts)
		}
	})
	t.Run("文本中的占位符", func(t *testing.T) {
		parts := splitReplyAt("你好[at:id:qq:123] 在吗")
		want := []replyAtPart{{Text: "你好"}, {At: message.FromUint64(123)}, {Text: " 在吗"}}
		assertReplyAtParts(t, parts, want)
	})
	t.Run("多个占位符与裸数字", func(t *testing.T) {
		parts := splitReplyAt("[at:id:456]请[at:id:qq:789]看")
		want := []replyAtPart{
			{At: message.FromUint64(456)},
			{Text: "请"},
			{At: message.FromUint64(789)},
			{Text: "看"},
		}
		assertReplyAtParts(t, parts, want)
	})
	t.Run("CRLF 与多行", func(t *testing.T) {
		parts := splitReplyAt("第一行\r\n[at:id:qq:1]\r\n第三行")
		want := []replyAtPart{{Text: "第一行\n"}, {At: message.FromUint64(1)}, {Text: "\n第三行"}}
		assertReplyAtParts(t, parts, want)
	})
	t.Run("代码围栏内不解析", func(t *testing.T) {
		in := "```\n[at:id:qq:1]\n```"
		parts := splitReplyAt(in)
		if len(parts) != 1 || parts[0].At != "" || parts[0].Text != in {
			t.Fatalf("围栏内占位符应保留原文, got %+v", parts)
		}
	})
	t.Run("非法 ID 不解析", func(t *testing.T) {
		parts := splitReplyAt("a[at:id:all]b")
		for _, p := range parts {
			if p.At != "" {
				t.Fatalf("@全体成员不应被解析, got %+v", parts)
			}
		}
	})
}

func assertReplyAtParts(t *testing.T, got, want []replyAtPart) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("段数应为 %d, got %d (%+v)", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 段应为 %+v, got %+v", i+1, want[i], got[i])
		}
	}
}

// TestStripReplyAt 验证文本出口的占位符剥离：占位符删除、其余内容保留、
// 代码围栏内的占位符不动、没有占位符时原样返回。
func TestStripReplyAt(t *testing.T) {
	if got := stripReplyAt("看[at:id:qq:1]这个"); got != "看这个" {
		t.Fatalf("应剥掉占位符, got %q", got)
	}
	fenced := "```\n[at:id:qq:1]\n```"
	if got := stripReplyAt(fenced); got != fenced {
		t.Fatalf("围栏内应保留, got %q", got)
	}
	if got := stripReplyAt("没有占位符"); got != "没有占位符" {
		t.Fatalf("无占位符应原样返回, got %q", got)
	}
}

// TestAppendGroupReply 验证群聊消息链组装：自动 @ 提及在前、文本占位符解析成
// 真实 @ 段、首段前的空格只在有自动 @ 时补。
func TestAppendGroupReply(t *testing.T) {
	t.Run("占位符", func(t *testing.T) {
		builder := msgchain.Builder().Group()
		appendGroupReply(builder, "你好[at:id:qq:123] 在吗", nil)
		segs := builder.Build().GetGroupMsg()
		assertSegments(t, segs, []string{"text:你好", "at:qq:123", "text: 在吗"})
	})
	t.Run("自动提及加占位符", func(t *testing.T) {
		builder := msgchain.Builder().Group()
		appendGroupReply(builder, "[at:id:qq:123] 看这里", []message.QID{message.FromUint64(9)})
		segs := builder.Build().GetGroupMsg()
		assertSegments(t, segs, []string{"at:qq:9", "at:qq:123", "text: 看这里"})
	})
	t.Run("无占位符保持原顺序", func(t *testing.T) {
		builder := msgchain.Builder().Group()
		appendGroupReply(builder, "你好", []message.QID{message.FromUint64(9)})
		segs := builder.Build().GetGroupMsg()
		assertSegments(t, segs, []string{"at:qq:9", "text: 你好"})
	})
	t.Run("重复目标只 @ 一次", func(t *testing.T) {
		builder := msgchain.Builder().Group()
		appendGroupReply(builder, "[at:id:qq:9] 重复[at:id:qq:9]", []message.QID{message.FromUint64(9)})
		segs := builder.Build().GetGroupMsg()
		assertSegments(t, segs, []string{"at:qq:9", "text: 重复"})
	})
}

// TestParseReplyAtID 校验去掉平台前缀后的全体提及目标，同时保留各平台用户 ID。
func TestParseReplyAtID(t *testing.T) {
	for _, tt := range []struct {
		raw  string
		want message.QID
		ok   bool
	}{
		{raw: "all"},
		{raw: "ALL"},
		{raw: "qq:all"},
		{raw: "qq:ALL"},
		{raw: "lil:all"},
		{raw: " lil:All "},
		{raw: "tg:all"},
		{raw: "fs:all"},
		{raw: "dc:all"},
		{raw: ""},
		{raw: "qq:12 3"},
		{raw: "qq:12\t3"},
		{raw: "123", want: "qq:123", ok: true},
		{raw: "qq:123", want: "qq:123", ok: true},
		{raw: "lil:123", want: "lil:123", ok: true},
		{raw: "tg:123", want: "tg:123", ok: true},
		{raw: "fs:ou_123", want: "fs:ou_123", ok: true},
		{raw: "dc:123", want: "dc:123", ok: true},
		{raw: "fs:ou_all", want: "fs:ou_all", ok: true},
	} {
		t.Run(tt.raw, func(t *testing.T) {
			got, ok := parseReplyAtID(tt.raw)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("parseReplyAtID(%q) = (%q, %v)，期望 (%q, %v)", tt.raw, got, ok, tt.want, tt.ok)
			}
		})
	}
}

// TestAppendGroupReplyRejectsAll 带平台前缀的全体提及不能进入出站消息链。
func TestAppendGroupReplyRejectsAll(t *testing.T) {
	for _, id := range []string{"all", "ALL", "qq:all", "qq:ALL", "lil:all", "lil:All"} {
		t.Run(id, func(t *testing.T) {
			builder := msgchain.Builder().Group()
			appendGroupReply(builder, "通知[at:id:"+id+"]", nil)
			assertSegments(t, builder.Build().GetGroupMsg(), []string{"text:通知"})
		})
	}
}

// TestProcessChatBatchFriendStripsAt 最终私聊回复须清理占位符，保留代码围栏内容，
// 且清理后为空的片段不能发送空消息。
func TestProcessChatBatchFriendStripsAt(t *testing.T) {
	for _, tt := range []struct {
		name  string
		reply string
		want  []string
	}{
		{name: "普通文本", reply: "你好", want: []string{"你好"}},
		{name: "提及占位符", reply: "你好 [at:id:qq:123]", want: []string{"你好 "}},
		{name: "代码围栏", reply: "示例\n```\n[at:id:qq:123]\n```\n再见[at:id:lil:456]", want: []string{"示例\n```\n[at:id:qq:123]\n```\n再见"}},
		{name: "多个片段", reply: "一[at:id:qq:123]\n|||\n二[at:id:tg:456]", want: []string{"一", "二"}},
		{name: "仅含占位符", reply: "[at:id:qq:123]"},
		{name: "忽略空片段", reply: "[at:id:qq:123]\n|||\n保留[at:id:qq:456]", want: []string{"保留"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				fakePlainChatReply(w, tt.reply)
			}))
			defer srv.Close()
			p := &AIChatPlugin{cfg: aiChatConfig{BaseURL: srv.URL, APIKey: "k", Model: "m", MaxContextTokens: 128000}}
			p.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
			chat, err := aichat.NewChatBot(srv.URL, "k", "m", "系统提示", 128000, nil, nil)
			if err != nil {
				t.Fatalf("NewChatBot 失败: %v", err)
			}
			b := &recordBot{}
			msg := testGroupMsg(1001, "你好")
			msg.MessageType = "private"
			msg.GroupId = ""
			if !p.processChatBatch(context.Background(), b, msg.Sender.UserId, false, chat, []message.Message{msg}) {
				t.Fatal("私聊批次应成功")
			}
			if got := b.sent(); !slices.Equal(got, tt.want) {
				t.Fatalf("发送文本 = %q，期望 %q", got, tt.want)
			}
		})
	}
}

// assertSegments 按 "type:值" 形式断言消息段序列（text 取文本，at 取 qq）。
func assertSegments(t *testing.T, segs []message.OB11Segment, want []string) {
	t.Helper()
	if len(segs) != len(want) {
		t.Fatalf("段数应为 %d, got %d (%+v)", len(want), len(segs), segs)
	}
	for i, seg := range segs {
		var got string
		switch seg.Type {
		case "text":
			if v, ok := seg.Data["text"].(string); ok {
				got = "text:" + v
			}
		case "at":
			if v, ok := seg.Data["qq"].(string); ok {
				got = "at:" + v
			}
		default:
			got = seg.Type
		}
		if got != want[i] {
			t.Fatalf("第 %d 段应为 %q, got %q (%+v)", i+1, want[i], got, segs)
		}
	}
}

// TestGroupCallbackAtPlaceholder 群聊 SendText 里的占位符解析为真实 @ 段，
// 并与首条自动 @ 发起人的提及共存。
func TestGroupCallbackAtPlaceholder(t *testing.T) {
	fb := &atRecordBot{}
	cbs := MakeGroupCallback(fb, message.FromUint64(1), message.FromUint64(2), message.FromUint64(3), slog.Default())
	if _, err := cbs.SendText("[at:id:qq:777] 你好"); err != nil {
		t.Fatalf("发送失败: %v", err)
	}
	if got := fb.atTargets(); len(got) != 2 || got[0] != message.FromUint64(2) || got[1] != message.FromUint64(777) {
		t.Fatalf("@ 目标应为 [发起人, 777], got %v", got)
	}
}

// TestFriendCallbackStripsAtPlaceholder 私聊没有真实 @ 段：占位符从发送文本
// 里剥掉，不把内部格式发给用户。
func TestFriendCallbackStripsAtPlaceholder(t *testing.T) {
	fb := &recordBot{}
	cbs := MakeFriendCallback(fb, message.FromUint64(1), slog.Default())
	if _, err := cbs.SendText("你好[at:id:qq:777]！"); err != nil {
		t.Fatalf("发送失败: %v", err)
	}
	if got := fb.sent(); len(got) != 1 || got[0] != "你好！" {
		t.Fatalf("私聊应剥掉占位符, got %v", got)
	}
	// 只剩占位符的片段剥完为空：不发送空消息
	if _, err := cbs.SendText("[at:id:qq:777]"); err != nil {
		t.Fatalf("发送失败: %v", err)
	}
	if got := fb.sent(); len(got) != 1 {
		t.Fatalf("空片段不应发送, got %v", got)
	}
}

// TestStreamDisplayTextStripsAt 流式展示是纯文本：占位符应剥掉，||| 显示为换行。
func TestStreamDisplayTextStripsAt(t *testing.T) {
	if got := streamDisplayText("看[at:id:qq:1]这个"); got != "看这个" {
		t.Fatalf("流式展示应剥掉占位符, got %q", got)
	}
	if got := streamDisplayText("一|||二[at:id:qq:1]"); got != "一\n\n二" {
		t.Fatalf("||| 应显示为换行且剥掉占位符, got %q", got)
	}
}
