package pluginaichat

import (
	"regexp"
	"strings"

	"github.com/jeanhua/AniaBot/common/model/message"
	"github.com/jeanhua/AniaBot/common/msgchain"
)

// @ 占位符：AI 在回复里写 [at:id:用户ID]，发送时解析为真实的 @ 消息段（群聊）。
// 占位符格式与 FriendlyText 展示给 AI 的 [at:id:…] 完全一致，模型可以直接把
// 消息前缀 [nickname:昵称 id:用户ID] 里的 id 抄进占位符，不必猜昵称、不必理解
// 各平台 @ 语法。代码围栏（``` 块）内的占位符是正文，不做解析——与 ||| 拆分
// 同一规则，避免把示例代码里的占位符误当成 @。
//
// 私聊 / 流式回复 / 面板试聊这类「发不出真实 @ 段」的出口不解析，改为把占位符
// 从展示文本里剥掉（见 stripReplyAt），不把内部格式泄漏给用户。
const atReplyPrefix = "[at:id:"

// replyAtPattern 匹配一个完整的 @ 占位符；ID 里不允许出现 ] 或换行，长度设上限
// 防止模型写出超长垃圾把消息撑爆。
var replyAtPattern = regexp.MustCompile(`\[at:id:([^\]\r\n]{1,64})\]`)

// replyAtPart 回复文本被 @ 占位符切开后的一段：Text 与 At 恰有一个非空。
type replyAtPart struct {
	Text string
	At   message.QID
}

// splitReplyAt 按 [at:id:…] 占位符把回复文本拆成「文本段 / @ 段」序列：
// 代码围栏外的占位符解析成 @ 段，其余原样保留（含换行）；没有生效的占位符时
// 返回单段原文，调用方无需区分有没有 at。
func splitReplyAt(text string) []replyAtPart {
	// 统一换行为 \n：模型输出可能带 \r\n（或罕见的 \r）
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	var parts []replyAtPart
	var current strings.Builder
	flush := func() {
		if current.Len() == 0 {
			return
		}
		parts = append(parts, replyAtPart{Text: current.String()})
		current.Reset()
	}

	inFence := false
	// 逐行处理：围栏标记按整行识别，与 splitBySeparator 保持一致
	for i, line := range strings.Split(normalized, "\n") {
		if i > 0 {
			current.WriteByte('\n')
		}
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			current.WriteString(line)
			continue
		}
		if inFence {
			current.WriteString(line)
			continue
		}
		rest := line
		for {
			loc := replyAtPattern.FindStringSubmatchIndex(rest)
			if loc == nil {
				current.WriteString(rest)
				break
			}
			current.WriteString(rest[:loc[0]])
			flush()
			if id, ok := parseReplyAtID(rest[loc[2]:loc[3]]); ok {
				parts = append(parts, replyAtPart{At: id})
			}
			rest = rest[loc[1]:]
		}
	}
	flush()

	if len(parts) == 0 {
		// 全是空文本：返回原文，交由调用方按原有语义处理
		return []replyAtPart{{Text: text}}
	}
	return parts
}

// parseReplyAtID 把占位符里的 ID 规范化为框架 QID：纯数字按 QQ 补 qq: 前缀，
// 其余平台 ID（qq: / tg: / fs: …）原样保留。空 ID、裸或带平台前缀的 "all"
// （@全体成员）与含空白的垃圾值不解析——@全体成员影响面太大，是否允许应由
// 产品显式决定，不开放给模型随手写。
func parseReplyAtID(raw string) (message.QID, bool) {
	id := strings.TrimSpace(raw)
	if id == "" || strings.ContainsAny(id, " \t\n") {
		return "", false
	}
	qid := message.FromString(id)
	target := qid.String()
	if _, local, ok := strings.Cut(target, ":"); ok {
		target = local
	}
	if strings.EqualFold(target, "all") {
		return "", false
	}
	return qid, true
}

// stripReplyAt 去掉文本中生效的 @ 占位符，保留其余内容。用于私聊、流式回复与
// 面板试聊等无法发送真实 @ 段的出口，避免把 [at:id:…] 内部格式暴露给用户。
func stripReplyAt(text string) string {
	if !strings.Contains(text, atReplyPrefix) {
		return text
	}
	parts := splitReplyAt(text)
	var sb strings.Builder
	sb.Grow(len(text))
	for _, p := range parts {
		if p.At == "" {
			sb.WriteString(p.Text)
		}
	}
	return sb.String()
}

// appendGroupReply 把一段回复文本按 @ 占位符解析后追加到群消息链：占位符换成
// 真实 @ 段，其余文本原样保留；lead 为调用方额外要 @ 的 ID（本批发言人 /
// 定时任务创建者，仅首条回复传入），非空时文本开头补一个空格，与旧行为一致。
// 同一条消息里重复的 @ 目标只保留一次（模型把发起人也写进占位符时不会双重 @）。
func appendGroupReply(builder msgchain.GroupChainBuilder, text string, lead []message.QID) {
	seen := make(map[message.QID]struct{}, len(lead)+2)
	for _, uid := range lead {
		if uid == "" {
			continue
		}
		if _, ok := seen[uid]; ok {
			continue
		}
		seen[uid] = struct{}{}
		builder.Mention(uid)
	}
	space := len(lead) > 0
	parts := splitReplyAt(text)
	for i, part := range parts {
		if part.At != "" {
			if _, ok := seen[part.At]; ok {
				continue
			}
			seen[part.At] = struct{}{}
			builder.Mention(part.At)
			continue
		}
		s := part.Text
		if i == 0 && space {
			s = " " + s
		}
		if s != "" {
			builder.Text(s)
		}
	}
}
