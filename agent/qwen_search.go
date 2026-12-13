package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
)

// qwenSearchBackend is the vendor-facing backend name. Unlike ddgs/brave/tavily
// it is not part of norma: ARTEX drives Qwen's hosted web_search itself, so the
// dependency stays on stock norma.
const qwenSearchBackend = "qwen"

// qwenSearchTimeout covers a full model inference plus several server-side
// search rounds and page extractions. Real multi-round searches took over four
// minutes, so 30s/120s/240s all cut them off prematurely.
const qwenSearchTimeout = 360 * time.Second

// qwenProbeTimeout keeps the settings-page test short. It only needs to prove
// the endpoint runs one hosted search, not complete a research pass.
const qwenProbeTimeout = 90 * time.Second

// qwenAnswerLimit caps the model write-up in runes. It is far above a short
// summary because hosted search answers contain the actual findings (numbers,
// dates, sources); cutting at 1500 bytes used to drop most of the content.
const qwenAnswerLimit = 4000

type qwenSearchResult struct {
	Title    string `json:"title"`
	URL      string `json:"url"`
	Position int    `json:"position"`
}

// qwenSearchOutput is one hosted-search call: the verified source URLs the
// gateway actually visited, plus the model's own write-up when it emits one.
type qwenSearchOutput struct {
	Results []qwenSearchResult
	Answer  string
	// Fetched lists the URLs the provider read in full with its hosted
	// web_extractor. Empty when the gateway runs search only.
	Fetched []string
}

type qwenOutputItem struct {
	Type   string `json:"type"`
	Action struct {
		Sources []struct {
			URL   string `json:"url"`
			Title string `json:"title"`
		} `json:"sources"`
	} `json:"action"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	URLs []string `json:"urls"`
}

// qwenSearchTools builds ARTEX's Qwen search tool from the active LLM profile
// credentials. It talks to the OpenAI-compatible Responses endpoint and lets the
// provider run the hosted tools: one call = one research pass (multi-round
// web_search plus page extraction) that returns the visited URLs and a
// model-written answer.
func qwenSearchTools(opts WebSearchOpts) []actool.CoreTool {
	if !opts.Enabled || opts.Backend != qwenSearchBackend {
		return nil
	}
	base := strings.TrimSpace(opts.QwenBaseURL)
	key := strings.TrimSpace(opts.QwenAPIKey)
	model := strings.TrimSpace(opts.QwenModel)
	if base == "" || key == "" || model == "" {
		return nil
	}
	client := qwenSearchClient(opts.Proxy)
	if client == nil {
		return nil
	}
	return []actool.CoreTool{qwenSearchTool(base, key, model, client)}
}

// QwenSearchProbe runs one bare hosted search so the settings page's 测试 button
// can verify endpoint, key and model quickly. It deliberately skips the
// research prompt and web_extractor. Returns the number of sources.
func QwenSearchProbe(ctx context.Context, baseURL, key, model, proxy, query string, limit int) (int, error) {
	base := strings.TrimSpace(baseURL)
	if base == "" {
		return 0, fmt.Errorf("千问搜索需要当前 LLM 配置的 Base URL")
	}
	if strings.TrimSpace(key) == "" {
		return 0, fmt.Errorf("千问搜索需要当前 LLM 配置的 API Key")
	}
	if strings.TrimSpace(model) == "" {
		return 0, fmt.Errorf("千问搜索需要当前 LLM 配置的模型名")
	}
	if !QwenModelSupported(model) {
		return 0, fmt.Errorf("当前激活的 LLM 模型不是 Qwen（%s）。请先在 LLM 配置中接入 Qwen 模型的 Responses 接口，例如 qwen3.7-plus、qwen3.6-plus、qwen3.5-plus、qwen3.6-flash、qwen3.5-flash、qwen3.7-max", strings.TrimSpace(model))
	}
	client := qwenSearchClient(proxy)
	if client == nil {
		return 0, fmt.Errorf("invalid search proxy URL")
	}
	client.Timeout = qwenProbeTimeout
	// The gateway does not strictly enforce tool_choice, so the probe text has
	// to ask for a web search explicitly; otherwise the model may answer from
	// memory and return zero sources.
	input := "请使用联网搜索查询并简要回答：" + strings.TrimSpace(query)
	payload := map[string]any{
		"model":       strings.TrimSpace(model),
		"input":       input,
		"tools":       []any{map[string]any{"type": "web_search"}},
		"tool_choice": "required",
		"stream":      false,
	}
	var raw []byte
	var status int
	for attempt := 0; ; attempt++ {
		body, st, err := qwenPost(ctx, client, qwenResponsesURL(base), strings.TrimSpace(key), payload)
		if err != nil {
			return 0, err
		}
		raw, status = body, st
		if status != http.StatusBadRequest || attempt >= 2 {
			break
		}
		if !qwenRelaxSearchPayload(payload, bytes.ToLower(raw)) {
			break
		}
	}
	if status < 200 || status >= 300 {
		return 0, fmt.Errorf("HTTP %d: %s", status, qwenTruncate(strings.TrimSpace(string(raw)), 300))
	}
	var parsed struct {
		Output []qwenOutputItem `json:"output"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return 0, fmt.Errorf("invalid JSON response: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return 0, fmt.Errorf("provider error: %s", parsed.Error.Message)
	}
	seen := map[string]bool{}
	for _, item := range parsed.Output {
		if item.Type != "web_search_call" {
			continue
		}
		for _, src := range item.Action.Sources {
			if src.URL == "" {
				continue
			}
			seen[src.URL] = true
		}
	}
	count := len(seen)
	if limit > 0 && count > limit {
		count = limit
	}
	return count, nil
}

// QwenModelSupported reports whether model names a Qwen-series model. Accepts
// provider-qualified ids such as "Qwen/Qwen3-Max" and versioned aliases such as
// "qwen-plus" or "qwen3.5-plus". It is only used to warn on the settings page
// and by QwenSearchProbe; the tool itself stays config-driven.
func QwenModelSupported(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = strings.TrimSpace(m[i+1:])
	}
	if !strings.HasPrefix(m, "qwen") {
		return false
	}
	if len(m) == len("qwen") {
		return true
	}
	switch m[len("qwen")] {
	case '-', '_', '.', ':':
		return true
	}
	c := m[len("qwen")]
	return c >= '0' && c <= '9'
}

func qwenSearchTool(base, key, model string, client *http.Client) actool.CoreTool {
	endpoint := qwenResponsesURL(base)
	return actool.Build(actool.Spec{
		Name: "qwen_search",
		Description: "Research the web with Qwen's server-side search. The provider runs multiple search rounds and, " +
			"when the model supports it, reads pages in depth with web_extractor, then returns a model-written " +
			"`answer` with the key findings across the aggregate of visited source URLs. The answer is " +
			"model-generated; use WebFetch to re-check a specific page when exact wording matters.",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{"type": "string", "description": "Search query"},
				"limit": map[string]any{"type": "integer", "description": "Maximum source URLs to return (1-20). Default 8", "minimum": 1, "maximum": 20},
			},
			"required": []any{"query"},
		},
		ReadOnly:   func(json.RawMessage) bool { return true },
		Concurrent: func(json.RawMessage) bool { return true },
		Permissions: func(_ context.Context, input json.RawMessage, _ permission.Context) permission.Decision {
			var in struct {
				Query string `json:"query"`
			}
			_ = json.Unmarshal(input, &in)
			return permission.AskUser("web search: " + in.Query)
		},
		Run: func(ctx context.Context, input json.RawMessage, _ *actool.ToolContext) (actool.Result, error) {
			var in struct {
				Query string `json:"query"`
				Limit int    `json:"limit"`
			}
			if err := json.Unmarshal(input, &in); err != nil {
				return actool.Errorf("invalid input"), nil
			}
			query := strings.TrimSpace(in.Query)
			if query == "" {
				return actool.Errorf("query must not be empty"), nil
			}
			res, err := qwenSearch(ctx, client, endpoint, key, model, query, in.Limit)
			if err != nil {
				return actool.Errorf("Qwen search failed: " + err.Error()), nil
			}
			payload := map[string]any{
				"backend": "qwen",
				"query":   query,
				"results": res.Results,
			}
			if res.Answer != "" {
				payload["answer"] = res.Answer
			}
			if len(res.Fetched) > 0 {
				payload["fetched"] = res.Fetched
			}
			out, _ := json.MarshalIndent(payload, "", "  ")
			return actool.Text(string(out)), nil
		},
	})
}

func qwenSearchClient(proxy string) *http.Client {
	client := &http.Client{Timeout: qwenSearchTimeout}
	if proxy = strings.TrimSpace(proxy); proxy != "" {
		parsed, err := url.Parse(proxy)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return nil
		}
		client.Transport = &http.Transport{Proxy: http.ProxyURL(parsed)}
	}
	return client
}

// qwenResponsesURL normalizes a profile base URL to the Responses endpoint,
// tolerating bases written with or without the /v1 suffix.
func qwenResponsesURL(base string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	switch {
	case strings.HasSuffix(b, "/responses"):
		return b
	case strings.HasSuffix(b, "/v1"):
		return b + "/responses"
	default:
		return b + "/v1/responses"
	}
}

func qwenSearch(ctx context.Context, client *http.Client, endpoint, key, model, query string, limit int) (qwenSearchOutput, error) {
	var out qwenSearchOutput
	if limit <= 0 {
		limit = 8
	}
	if limit > 20 {
		limit = 20
	}
	payload := map[string]any{
		"model": model,
		"input": qwenResearchPrompt(query),
		"tools": qwenSearchToolList(),
		// auto lets the model stop after the searches it considers enough
		// instead of being forced through a full research pass every call.
		"tool_choice": "auto",
		"stream":      false,
	}
	// Some OpenAI-compatible gateways reject tool_choice or the extractor tool.
	// Relax one offending knob per 400 and retry, so a search still runs on the
	// widest range of gateways; three attempts max.
	var raw []byte
	var status int
	for attempt := 0; ; attempt++ {
		body, st, err := qwenPost(ctx, client, endpoint, key, payload)
		if err != nil {
			return out, err
		}
		raw, status = body, st
		if status != http.StatusBadRequest || attempt >= 2 {
			break
		}
		if !qwenRelaxSearchPayload(payload, bytes.ToLower(raw)) {
			break
		}
	}
	if status < 200 || status >= 300 {
		return out, fmt.Errorf("HTTP %d: %s", status, qwenTruncate(strings.TrimSpace(string(raw)), 300))
	}

	// Only web_search_call sources are URLs the gateway actually visited; the
	// model's prose is kept separately so it can never invent source links.
	var parsed struct {
		Output     []qwenOutputItem `json:"output"`
		OutputText string           `json:"output_text"`
		Error      *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return out, fmt.Errorf("invalid JSON response: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return out, fmt.Errorf("provider error: %s", parsed.Error.Message)
	}

	// Sources come from every web_search_call in the response: the provider
	// searches in several rounds, and stopping once `limit` was reached within
	// the first round is what used to hide most of the research.
	seen := map[string]bool{}
	fetchedSeen := map[string]bool{}
	for _, item := range parsed.Output {
		switch item.Type {
		case "web_search_call":
			for _, src := range item.Action.Sources {
				if src.URL == "" {
					continue
				}
				key, clean := qwenNormalizeURL(src.URL)
				if seen[key] {
					continue
				}
				seen[key] = true
				title := strings.TrimSpace(src.Title)
				if title == "" {
					title = qwenURLHost(clean)
				}
				out.Results = append(out.Results, qwenSearchResult{
					Title:    title,
					URL:      clean,
					Position: len(out.Results) + 1,
				})
			}
		case "web_extractor_call":
			for _, u := range item.URLs {
				_, clean := qwenNormalizeURL(strings.TrimSpace(u))
				if clean == "" || fetchedSeen[clean] || len(out.Fetched) >= 8 {
					continue
				}
				fetchedSeen[clean] = true
				out.Fetched = append(out.Fetched, clean)
			}
		}
	}
	if len(out.Results) > limit {
		out.Results = out.Results[:limit]
	}
	out.Answer = qwenAnswer(parsed.OutputText, parsed.Output)
	if len(out.Results) == 0 {
		hint := "does the endpoint support the hosted web_search tool?"
		if out.Answer != "" {
			hint = "the model answered without citing sources; the endpoint may not expose hosted web_search"
		}
		return out, fmt.Errorf("no web_search sources returned (%s)", hint)
	}
	return out, nil
}

// qwenResearchPrompt steers the hosted model into a research pass instead of a
// one-shot snippet lookup: multiple rounds, numbers/dates kept, and facts kept
// apart from speculation.
func qwenResearchPrompt(query string) string {
	return "你是严谨的联网研究助手。请围绕下面的问题做研究式检索：\n\n" + query + "\n\n" +
		"要求：\n" +
		"1. 必须先联网搜索再作答，不要仅凭已有知识回答；可以按需要多轮搜索，并打开权威页面核实，优先使用官方文档和一手来源。\n" +
		"2. 先给出直接结论，再列出 3-6 条关键发现，包含关键数字、日期、版本号与确切结论。\n" +
		"3. 区分事实与推断；信息不确定或来源冲突时明确说明。\n" +
		"4. 不要在回答末尾罗列来源清单，系统会单独汇总来源链接。"
}

// qwenSearchToolList declares the hosted tools. Thinker behavior is left to
// the provider default because ARTEX does not send a reasoning field.
func qwenSearchToolList() []any {
	return []any{
		map[string]any{"type": "web_search"},
		map[string]any{"type": "web_extractor"},
	}
}

// qwenRelaxSearchPayload drops one unsupported field after a 400 and reports
// whether a retry makes sense.
func qwenRelaxSearchPayload(payload map[string]any, lower []byte) bool {
	if _, ok := payload["tool_choice"]; ok && bytes.Contains(lower, []byte("tool_choice")) {
		delete(payload, "tool_choice")
		return true
	}
	if qwenHasExtractor(payload) &&
		(bytes.Contains(lower, []byte("extractor")) || bytes.Contains(lower, []byte("web_fetch"))) {
		qwenRemoveExtractor(payload)
		return true
	}
	return false
}

func qwenHasExtractor(payload map[string]any) bool {
	tools, _ := payload["tools"].([]any)
	for _, t := range tools {
		if m, ok := t.(map[string]any); ok && m["type"] == "web_extractor" {
			return true
		}
	}
	return false
}

func qwenRemoveExtractor(payload map[string]any) {
	tools, _ := payload["tools"].([]any)
	kept := make([]any, 0, len(tools))
	for _, t := range tools {
		if m, ok := t.(map[string]any); ok && m["type"] == "web_extractor" {
			continue
		}
		kept = append(kept, t)
	}
	payload["tools"] = kept
}

// qwenPost sends one Responses request and returns the raw body plus status so
// the caller can inspect a 4xx (e.g. an unsupported tool_choice) before failing.
func qwenPost(ctx context.Context, client *http.Client, endpoint, key string, payload map[string]any) ([]byte, int, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return raw, resp.StatusCode, nil
}

// qwenAnswer returns the model's research write-up (preferring the convenience
// `output_text` field, else the `message` items). The provider puts the real
// findings in the message content even when `output_text` is empty on this
// gateway, so both are consulted. Empty when only sources come back.
func qwenAnswer(top string, items []qwenOutputItem) string {
	if s := strings.TrimSpace(top); s != "" {
		return qwenTruncate(s, qwenAnswerLimit)
	}
	var parts []string
	for _, item := range items {
		if item.Type != "message" {
			continue
		}
		for _, c := range item.Content {
			if (c.Type == "output_text" || c.Type == "text") && strings.TrimSpace(c.Text) != "" {
				parts = append(parts, strings.TrimSpace(c.Text))
			}
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return qwenTruncate(strings.Join(parts, "\n"), qwenAnswerLimit)
}

// qwenNormalizeURL returns a dedupe key and a cleaned URL. Fragments point at
// the same page, so they are dropped; the host is lowercased for the key only,
// leaving the returned URL otherwise intact.
func qwenNormalizeURL(raw string) (key, clean string) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw, raw
	}
	fragless := *u
	fragless.Fragment = ""
	clean = fragless.String()
	key = strings.ToLower(u.Host) + u.EscapedPath()
	if u.RawQuery != "" {
		key += "?" + u.RawQuery
	}
	return key, clean
}

func qwenURLHost(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return raw
}

func qwenTruncate(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}
