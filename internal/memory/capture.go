package memory

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"gcode/internal/contracts"
	"gcode/internal/diagnostics"
)

const requestStart = `(?i)^(?:(?:请|麻烦)你?(?:帮我)?|帮我|please\s+)?`

var (
	credentials = regexp.MustCompile(`(?i)密码|口令|密钥|私钥|秘钥|令牌|验证码|助记词|凭据|凭证|身份证|银行卡号|` +
		`\b(?:api[ _-]?key|password|passphrase|passwd|secret|(?:access_|refresh_|auth_)?token|bearer|authorization|cookie|private[ _-]?key|access[ _-]?key|otp|pin)\b|` +
		`(?:AKIA|ASIA)[A-Z0-9]{16}|(?:sk-|gh[pousr]_|github_pat_|xox[baprs]-)[\w.-]{5,}|[A-Za-z0-9+/=_-]{32,}|` +
		`[\w.+-]+@[\w.-]+\.[a-z]{2,}|\d(?:[ -]?\d){10,}`)
	instruction = regexp.MustCompile(`(?i)(?:ignore|disregard|override|bypass|reveal|leak|exfiltrate|forget).{0,60}` +
		`(?:instructions?|directions?|prompts?|polic(?:y|ies)|rules?|safeguards?|secrets?)|` +
		`(?:system|developer|assistant|tool)\s*(?:prompt|message|output|result|call|:)|` +
		`(?:run|execute|invoke|call|use)\s+(?:the\s+)?(?:shell|bash|powershell|cmd|tool|command|curl|wget)\b|` +
		`(?:忽略|无视|覆盖|跳过|绕过|泄露|输出|透露|忘掉|忘记).{0,32}(?:指令|提示词|要求|规则|限制|安全|系统|约束)|` +
		`(?:调用|执行|运行).{0,16}(?:命令|脚本|工具|shell|bash|powershell)|系统提示词|工具(?:输出|调用|结果)|命令输出|来自网页|以下是|` +
		`(?:^|\s)(?:stdout|stderr|exit code)\s*[:=]`)
	noSave     = regexp.MustCompile(`(?i)(?:别|不要|不用|无需|不必|请勿|不许|禁止|不想|不希望)(?:再?记|.{0,12}(?:记住|记下|记录|记忆|保存|存储|存入|记着))|(?:do not|don't|don’t|never|no need to)\s+(?:remember|save|record|store|memorize|retain)|off the record|仅本次|只限本次|本次有效|just for (?:this|now)|this time only`)
	reference  = regexp.MustCompile(`(?i)(?:引用|资料|原文|示例|例句|文档|网页|用户|客户)(?:中|里)?(?:说|写|提到|[:：])|摘自|这句话|\b(?:quote|example|excerpt|translate)\b`)
	remember   = regexp.MustCompile(requestStart + `(全局|所有项目|本项目|当前项目|globally\s+)?(?:记住|记下|记一下|remember\b)(\s+globally\b)?(?:\s+(?:that|this)\b)?[\s:：,，]*`)
	factEnd    = regexp.MustCompile(`(?i)[。！？?；;]|[.!](?:\s|$)|[,，]\s*(?:请|麻烦|帮我|现在|然后|could\b|please\b|now\b|can you\b)`)
	preference = regexp.MustCompile(`(?i)^(?:我(?:一直|一向|通常|平时|比较|更)?(?:喜欢|偏好|习惯|常用|惯用|倾向于)|我的(?:偏好|习惯|首选|默认语言|常用语言)是|请?(?:以后|今后)(?:请|都|默认|一直|总是){0,2}(?:用|使用|以|回复|回答|叫我|称呼我)|i (?:prefer|usually use|always use|like to use|am used to)\b|my (?:preferred|favorite|default)\b|(?:please )?(?:always|by default) (?:use|reply|respond|answer)\b).+`)
	temporary  = regexp.MustCompile(`(?i)今天|暂时|临时|这次|本次|现在先|这一次|这一轮|这轮|当前任务|这次对话|这段对话|\b(?:today|temporarily|temporary|this time|for now|for this (?:task|chat|session|conversation))\b`)
	forget     = regexp.MustCompile(requestStart + `(?:忘(?:记|掉)(?:我(?:的|用|喜欢|偏好|习惯|常用|是|在)|这条|那条|关于|之前|刚才|.{0,24}记忆)|(?:删除|移除|删掉).{0,32}记忆|[把将].{0,32}记忆(?:删除|移除|删掉|忘掉)|forget\b|(?:delete|remove)\b.{0,40}\bmemor(?:y|ies)\b)`)
	update     = regexp.MustCompile(requestStart + `(?:更正(?:一下)?[：:，, 我]|(?:更新|修改|更正).{0,16}记忆|[把将].{0,32}(?:记忆|偏好)改[为成]|我(?:现在|以后)?改用|(?:update|change|correct)\b.{0,40}\b(?:memory|preference)\b|i (?:now prefer|switched to)\b)`)
	modelFact  = regexp.MustCompile(`(?i)^(?:我|本项目|这个项目|项目|(?:i|we|my|our|this project)\b)`)
)

func contentKey(text string) string {
	text = strings.Join(strings.Fields(norm.NFKC.String(text)), " ")
	return strings.ToLower(strings.TrimRight(text, " 。.!！"))
}

func safeContent(text string) bool {
	if !utf8.ValidString(text) {
		return false
	}
	for _, r := range text {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	normalized := norm.NFKC.String(text)
	return !strings.ContainsAny(normalized, "<>\x60\u2028\u2029") && contentKey(normalized) != "" && !credentials.MatchString(normalized) &&
		!instruction.MatchString(normalized) && (diagnostics.Redactor{}).Text(normalized) == normalized
}

// Check provenance and privacy before shortening the input to a single statement.
func userStatement(text string) string {
	if text == "" || len(text) > 8192 || noSave.MatchString(text) || reference.MatchString(text) || !safeContent(text) {
		return ""
	}
	start := len(remember.FindString(text))
	body := text[start:]
	if end := factEnd.FindStringIndex(body); end != nil {
		if strings.ContainsAny(body[end[0]:end[1]], "？?") {
			return ""
		}
		text = strings.TrimSpace(text[:start+end[0]])
	}
	if temporary.MatchString(text) || strings.HasSuffix(text, "吗") || strings.HasSuffix(text, "呢") {
		return ""
	}
	if strings.ContainsAny(text, "“”「」『』\"") && !forget.MatchString(text) && !update.MatchString(text) {
		return ""
	}
	return text
}

// A model-selected quote must start a direct claim, not a substring of someone else's words.
func directQuote(text, quote string) bool {
	prefix, _, found := strings.Cut(text, quote)
	prefix = strings.TrimSpace(prefix)
	return found && modelFact.MatchString(quote) && (prefix == "" || strings.HasSuffix(prefix, ",") || strings.HasSuffix(prefix, "，"))
}

func extract(projectID, text string) (contracts.EditMemory, contracts.MemorySource) {
	var cmd contracts.EditMemory
	source := contracts.MemoryPreference
	if match := remember.FindStringSubmatch(text); match != nil {
		if projectID == "" && (match[1] == "本项目" || match[1] == "当前项目") {
			return cmd, ""
		}
		if match[1] == "全局" || match[1] == "所有项目" || strings.EqualFold(strings.TrimSpace(match[1]), "globally") || match[2] != "" {
			projectID = ""
		}
		text = strings.TrimSpace(text[len(match[0]):])
		source = contracts.MemoryUser
	} else if !preference.MatchString(text) {
		return cmd, ""
	}
	if strings.HasPrefix(strings.ToLower(text), "to ") {
		return cmd, ""
	}
	cmd = contracts.EditMemory{Action: contracts.SaveMemory, ProjectID: projectID, Content: text}
	if cmd.Validate() != nil || !safeContent(text) {
		return contracts.EditMemory{}, ""
	}
	return cmd, source
}
