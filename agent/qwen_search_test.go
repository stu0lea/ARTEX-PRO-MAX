package agent

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

type qwenRoundTripper func(*http.Request) (*http.Response, error)

func (f qwenRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestQwenSearchToolUsesResponsesWebSearch(t *testing.T) {
	const body = `{
		"output_text": "ARTEX is a task engine.",
		"output": [
			{"type":"reasoning"},
			{"type":"web_search_call","action":{"sources":[
				{"type":"url","url":"https://example.test/a#intro","title":"A Intro"},
				{"type":"url","url":"https://example.test/a#details"},
				{"type":"url","url":"https://example.org/b"}
			]}},
			{"type":"web_extractor_call","urls":["https://read.test/page#body"],"goal":"read"},
			{"type":"message","content":[{"type":"output_text","text":"ARTEX is a task engine."}]}
		]
	}`
	client := &http.Client{Transport: qwenRoundTripper(func(r *http.Request) (*http.Response, error) {
		if got := r.URL.String(); got != "https://qwen.example/compatible-mode/v1/responses" {
			t.Errorf("request URL = %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("authorization = %q", got)
		}
		raw, _ := io.ReadAll(r.Body)
		for _, want := range []string{
			`"model":"qwen-plus"`,
			`"type":"web_search"`,
			`"type":"web_extractor"`,
			`"tool_choice":"auto"`,
			`ARTEX`,
		} {
			if !strings.Contains(string(raw), want) {
				t.Errorf("request body missing %s: %s", want, raw)
			}
		}
		if strings.Contains(string(raw), `"reasoning"`) {
			t.Errorf("request body must not send reasoning: %s", raw)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
		}, nil
	})}
	tool := qwenSearchTool("https://qwen.example/compatible-mode/v1", "test-key", "qwen-plus", client)
	result, err := tool.Call(context.Background(), []byte(`{"query":"ARTEX","limit":5}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	flat := result.Flatten()
	if result.IsError {
		t.Fatalf("unexpected tool error: %s", flat)
	}
	if strings.Count(flat, "https://example.test/a") != 1 {
		t.Errorf("duplicate source not deduped: %s", flat)
	}
	if strings.Contains(flat, "#intro") || strings.Contains(flat, "#details") {
		t.Errorf("fragment not stripped from source URL: %s", flat)
	}
	if !strings.Contains(flat, "A Intro") {
		t.Errorf("provider source title not used: %s", flat)
	}
	if !strings.Contains(flat, "https://example.org/b") || !strings.Contains(flat, "example.org") {
		t.Errorf("missing second source or host title: %s", flat)
	}
	if !strings.Contains(flat, `"answer": "ARTEX is a task engine."`) {
		t.Errorf("model answer not surfaced: %s", flat)
	}
	if !strings.Contains(flat, `"fetched"`) || !strings.Contains(flat, "https://read.test/page") {
		t.Errorf("extractor URLs not surfaced: %s", flat)
	}
}

func TestQwenSearchDropsToolChoiceWhenGatewayRejectsIt(t *testing.T) {
	var calls int
	client := &http.Client{Transport: qwenRoundTripper(func(r *http.Request) (*http.Response, error) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		if calls == 1 {
			if !strings.Contains(string(raw), `"tool_choice":"auto"`) {
				t.Errorf("first body = %s, want tool_choice auto", raw)
			}
			return &http.Response{
				StatusCode: http.StatusBadRequest,
				Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"unsupported parameter: tool_choice"}}`)),
				Header:     make(http.Header),
			}, nil
		}
		if strings.Contains(string(raw), `"tool_choice"`) {
			t.Errorf("retry body still sends tool_choice: %s", raw)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"output":[{"type":"web_search_call","action":{"sources":[{"url":"https://q.example/x"}]}}]}`)),
			Header:     make(http.Header),
		}, nil
	})}
	tool := qwenSearchTool("https://q.example/compatible-mode/v1", "k", "qwen-plus", client)
	result, err := tool.Call(context.Background(), []byte(`{"query":"x"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("unexpected tool error: %s", result.Flatten())
	}
	if calls != 2 {
		t.Errorf("calls = %d, want 2", calls)
	}
	if !strings.Contains(result.Flatten(), "https://q.example/x") {
		t.Errorf("fallback result missing source: %s", result.Flatten())
	}
}

func TestQwenSearchDropsExtractorWhenGatewayRejectsIt(t *testing.T) {
	var calls int
	client := &http.Client{Transport: qwenRoundTripper(func(r *http.Request) (*http.Response, error) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		if calls == 1 {
			if !strings.Contains(string(raw), `"web_extractor"`) {
				t.Errorf("first body missing web_extractor: %s", raw)
			}
			return &http.Response{
				StatusCode: http.StatusBadRequest,
				Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"InvalidParameter: The web_extractor tool must be executed with web_search tool."}}`)),
				Header:     make(http.Header),
			}, nil
		}
		if strings.Contains(string(raw), `"web_extractor"`) {
			t.Errorf("retry still sends web_extractor: %s", raw)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"output":[{"type":"web_search_call","action":{"sources":[{"url":"https://q.example/x"}]}}]}`)),
			Header:     make(http.Header),
		}, nil
	})}
	tool := qwenSearchTool("https://q.example/compatible-mode/v1", "k", "qwen3.8-flash", client)
	result, err := tool.Call(context.Background(), []byte(`{"query":"x"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("unexpected tool error: %s", result.Flatten())
	}
	if calls != 2 {
		t.Errorf("calls = %d, want 2", calls)
	}
}

func TestQwenSearchAggregatesSourcesAcrossRounds(t *testing.T) {
	const body = `{"output":[
		{"type":"web_search_call","action":{"sources":[
			{"url":"https://first.test/1"},
			{"url":"https://first.test/2"}
		]}},
		{"type":"web_search_call","action":{"sources":[
			{"url":"https://second.test/3"},
			{"url":"https://second.test/4"},
			{"url":"https://first.test/1"}
		]}}
	]}`
	client := &http.Client{Transport: qwenRoundTripper(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
		}, nil
	})}
	tool := qwenSearchTool("https://q.example/compatible-mode/v1", "k", "qwen3.8-flash", client)
	result, err := tool.Call(context.Background(), []byte(`{"query":"x","limit":3}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	flat := result.Flatten()
	if result.IsError {
		t.Fatalf("unexpected tool error: %s", flat)
	}
	for _, want := range []string{"https://first.test/1", "https://first.test/2", "https://second.test/3"} {
		if !strings.Contains(flat, want) {
			t.Errorf("aggregated sources missing %s: %s", want, flat)
		}
	}
	if strings.Contains(flat, "https://second.test/4") {
		t.Errorf("source list not capped at limit: %s", flat)
	}
	if strings.Count(flat, "https://first.test/1") != 1 {
		t.Errorf("source across rounds not deduped: %s", flat)
	}
}

func TestQwenSearchKeepsLongChineseAnswer(t *testing.T) {
	answer := strings.Repeat("研究结论包含关键数字与日期。", 200) + "END-MARK"
	body := `{"output":[` +
		`{"type":"web_search_call","action":{"sources":[{"url":"https://q.example/x"}]}},` +
		`{"type":"message","content":[{"type":"output_text","text":"` + answer + `"}]}]}`
	client := &http.Client{Transport: qwenRoundTripper(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
		}, nil
	})}
	tool := qwenSearchTool("https://q.example/compatible-mode/v1", "k", "qwen3.8-flash", client)
	result, err := tool.Call(context.Background(), []byte(`{"query":"x"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	flat := result.Flatten()
	if result.IsError {
		t.Fatalf("unexpected tool error: %s", flat)
	}
	if !strings.Contains(flat, "END-MARK") {
		t.Errorf("long Chinese answer truncated before its end (len=%d): %s", len(answer), flat)
	}
}

func TestQwenTruncateIsRuneSafe(t *testing.T) {
	got := qwenTruncate(strings.Repeat("中", 10), 3)
	if got != "中中中..." {
		t.Errorf("qwenTruncate = %q", got)
	}
	if !utf8.ValidString(got) {
		t.Errorf("qwenTruncate produced invalid UTF-8: %q", got)
	}
	if qwenTruncate("short", 10) != "short" {
		t.Errorf("short string should pass through")
	}
}

func TestQwenSearchToolsRespectSettings(t *testing.T) {
	full := WebSearchOpts{Enabled: true, Backend: "qwen", QwenBaseURL: "https://qwen.example/v1", QwenAPIKey: "k", QwenModel: "qwen-plus"}
	if got := qwenSearchTools(full); len(got) != 1 {
		t.Fatalf("qwen tools = %d, want 1", len(got))
	}
	for _, opts := range []WebSearchOpts{
		{Enabled: false, Backend: "qwen", QwenBaseURL: "https://qwen.example/v1", QwenAPIKey: "k", QwenModel: "m"},
		{Enabled: true, Backend: "deepseek", QwenBaseURL: "https://qwen.example/v1", QwenAPIKey: "k", QwenModel: "m"},
		{Enabled: true, Backend: "qwen", QwenAPIKey: "k", QwenModel: "m"},
		{Enabled: true, Backend: "qwen", QwenBaseURL: "https://qwen.example/v1", QwenModel: "m"},
		{Enabled: true, Backend: "qwen", QwenBaseURL: "https://qwen.example/v1", QwenAPIKey: "k"},
	} {
		if got := qwenSearchTools(opts); len(got) != 0 {
			t.Fatalf("qwen tools enabled for opts %+v", opts)
		}
	}
}

func TestQwenResponsesURL(t *testing.T) {
	cases := map[string]string{
		"https://dashscope.aliyuncs.com/compatible-mode/v1":           "https://dashscope.aliyuncs.com/compatible-mode/v1/responses",
		"https://dashscope.aliyuncs.com/compatible-mode/v1/":          "https://dashscope.aliyuncs.com/compatible-mode/v1/responses",
		"https://dashscope.aliyuncs.com/compatible-mode/v1/responses": "https://dashscope.aliyuncs.com/compatible-mode/v1/responses",
		"https://gw.example": "https://gw.example/v1/responses",
	}
	for in, want := range cases {
		if got := qwenResponsesURL(in); got != want {
			t.Errorf("qwenResponsesURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestQwenModelSupported(t *testing.T) {
	for _, model := range []string{
		"qwen", "qwen-plus", "qwen3-max", "qwen3.7-plus", "Qwen/Qwen3-Max",
		"qwen3.6-flash", "QWEN3.5-PLUS", " qwen3.5-plus ",
	} {
		if !QwenModelSupported(model) {
			t.Errorf("QwenModelSupported(%q) = false, want true", model)
		}
	}
	for _, model := range []string{"", "gpt-5", "deepseek-chat", "qwenish", "my-qwen-plus"} {
		if QwenModelSupported(model) {
			t.Errorf("QwenModelSupported(%q) = true, want false", model)
		}
	}
}

func TestQwenSearchProbeRejectsNonQwenModel(t *testing.T) {
	if _, err := QwenSearchProbe(context.Background(), "https://q.example/v1", "k", "gpt-5", "", "x", 3); err == nil {
		t.Fatal("probe accepted a non-Qwen model")
	}
}

func TestQwenSearchProbeHitsResponsesEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/compatible-mode/v1/responses" {
			t.Errorf("probe path = %q", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		for _, want := range []string{`"tool_choice":"required"`, `"type":"web_search"`, `联网搜索`, `ARTEX`} {
			if !strings.Contains(string(raw), want) {
				t.Errorf("probe body missing %s: %s", want, raw)
			}
		}
		for _, unwanted := range []string{`"web_extractor"`, "研究助手"} {
			if strings.Contains(string(raw), unwanted) {
				t.Errorf("probe body should stay lightweight, found %s: %s", unwanted, raw)
			}
		}
		_, _ = io.WriteString(w, `{"output":[{"type":"web_search_call","action":{"sources":[{"url":"https://a.test"},{"url":"https://b.test"}]}}]}`)
	}))
	defer srv.Close()
	n, err := QwenSearchProbe(context.Background(), srv.URL+"/compatible-mode/v1", "k", "qwen-plus", "", "ARTEX", 5)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("probe count = %d, want 2", n)
	}
}
