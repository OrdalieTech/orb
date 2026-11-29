package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"testing/iotest"
	"time"

	"github.com/OrdalieTech/orb/ai"
)

// sseRecord is one event scanSSE handed out, copied out of its reused buffers.
type sseRecord struct {
	name, data, raw string
	eof             bool
}

func scanSSERecords(reader io.Reader) ([]sseRecord, error) {
	var records []sseRecord
	err := scanSSE(reader, func(event *sseEvent) error {
		records = append(records, sseRecord{string(event.name), string(event.data), string(event.raw), event.eof})
		return nil
	})
	return records, err
}

// referenceSSERecords is the WHATWG event-stream line grammar written plainly:
// lines end at CRLF, CR or LF, a blank line dispatches, and lines pending at
// the end of input form one event marked eof.
func referenceSSERecords(input []byte) []sseRecord {
	var records []sseRecord
	var name, data, raw []byte
	addLine := func(line []byte) {
		if len(line) == 0 {
			if len(raw) != 0 {
				records = append(records, sseRecord{string(name), string(data), string(raw), false})
			}
			name, data, raw = nil, nil, nil
			return
		}
		raw = append(append(raw, line...), '\n')
		field, value, _ := bytes.Cut(line, []byte(":"))
		value = bytes.TrimPrefix(value, []byte(" "))
		switch string(field) {
		case "event":
			name = append(name[:0], value...)
		case "data":
			data = append(append(data, value...), '\n')
		}
	}
	start := 0
	for index := 0; index < len(input); index++ {
		if input[index] != '\n' && input[index] != '\r' {
			continue
		}
		addLine(input[start:index])
		if input[index] == '\r' && index+1 < len(input) && input[index+1] == '\n' {
			index++
		}
		start = index + 1
	}
	if start < len(input) {
		addLine(input[start:])
	}
	if len(raw) != 0 {
		records = append(records, sseRecord{string(name), string(data), string(raw), true})
	}
	return records
}

// A long line arriving in small reads, as a large response.completed event
// does through a proxy flushing small chunks, used to be searched again from
// its start on every read: a 1 MiB line read a byte at a time took 17s.
func TestScanSSELongLineInSmallReadsIsLinear(t *testing.T) {
	input := append(append([]byte("data: "), bytes.Repeat([]byte("a"), 1<<20)...), "\n\n"...)
	started := time.Now()
	records, err := scanSSERecords(iotest.OneByteReader(bytes.NewReader(input)))
	if err != nil || len(records) != 1 || len(records[0].data) != 1<<20+1 {
		t.Fatalf("records = %d, err = %v", len(records), err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("a 1 MiB line read a byte at a time took %s", elapsed)
	}
}

// splitReader returns its input in pieces whose sizes cycle through sizes.
type splitReader struct {
	input []byte
	sizes []byte
	next  int
}

func (reader *splitReader) Read(buffer []byte) (int, error) {
	if len(reader.input) == 0 {
		return 0, io.EOF
	}
	size := 1
	if len(reader.sizes) > 0 {
		size = int(reader.sizes[reader.next%len(reader.sizes)]) + 1
		reader.next++
	}
	size = min(size, len(buffer), len(reader.input))
	copy(buffer, reader.input[:size])
	reader.input = reader.input[size:]
	return size, nil
}

func FuzzScanSSE(f *testing.F) {
	for _, seed := range []string{
		"data: {\"a\":1}\n\n",
		"event: message_start\r\ndata: {}\r\n\r\n",
		"data: one\rdata: two\r\r",
		": comment\n\ndata:x\ndata: y\n\nevent:e\n",
		"data: [DONE]\n\n",
		"\r\n\r\n\n\r",
		"data: trailing",
	} {
		f.Add([]byte(seed), []byte{0, 3, 1})
	}
	f.Fuzz(func(t *testing.T, input, sizes []byte) {
		want := referenceSSERecords(input)
		for name, reader := range map[string]io.Reader{
			"whole":   bytes.NewReader(input),
			"onebyte": iotest.OneByteReader(bytes.NewReader(input)),
			"split":   &splitReader{input: input, sizes: sizes},
			"dataerr": iotest.DataErrReader(bytes.NewReader(input)),
		} {
			got, err := scanSSERecords(reader)
			if err != nil {
				t.Fatalf("%s: err = %v", name, err)
			}
			if len(got) != len(want) {
				t.Fatalf("%s: %d events, want %d\ngot  %+v\nwant %+v", name, len(got), len(want), got, want)
			}
			for index := range got {
				if got[index] != want[index] {
					t.Fatalf("%s: event %d = %+v, want %+v", name, index, got[index], want[index])
				}
			}
		}
		// The provider readers on top must neither panic nor hang.
		ignore := func(json.RawMessage) error { return nil }
		_ = readSSE(bytes.NewReader(input), ignore)
		_ = readOpenAICodexSSE(bytes.NewReader(input), ignore)
		_ = readGoogleSSE(bytes.NewReader(input), ignore)
		_ = readPiMessagesEvents(bytes.NewReader(input), func(piMessagesWireEvent) error { return nil })
	})
}

type fuzzBodyKey struct{}

// fuzzBodyClient answers every request with the body carried in the request
// context, as a 200 event stream.
var fuzzBodyClient = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
	if request.Body != nil {
		_, _ = io.Copy(io.Discard, request.Body)
		_ = request.Body.Close()
	}
	body, _ := request.Context().Value(fuzzBodyKey{}).([]byte)
	return &http.Response{
		StatusCode: http.StatusOK, Status: "200 OK",
		Header:  http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:    io.NopCloser(bytes.NewReader(body)),
		Request: request,
	}, nil
})}

type fuzzProviderFamily struct {
	name   string
	stream func(ctx context.Context, options ai.StreamOptions) (ai.AssistantMessageEventStream, error)
}

func fuzzProviderFamilies() []fuzzProviderFamily {
	codexToken := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"https://api.openai.com/auth":{"chatgpt_account_id":"acct_fuzz"}}`)) + ".signature"
	sse := ai.TransportSSE
	userContext := ai.Context{Messages: ai.MessageList{&ai.UserMessage{Content: ai.NewUserText("hi")}}}
	return []fuzzProviderFamily{
		{"openai-completions", func(ctx context.Context, options ai.StreamOptions) (ai.AssistantMessageEventStream, error) {
			model := &ai.Model{ID: "fixture-model", API: ai.APIOpenAICompletions, Provider: "openai", BaseURL: "https://fixture.invalid/v1", Input: ai.InputModalities{ai.InputText}}
			return StreamOpenAICompletionsWithOptions(ctx, model, userContext, &OpenAICompletionsOptions{StreamOptions: options})
		}},
		{"openrouter-completions", func(ctx context.Context, options ai.StreamOptions) (ai.AssistantMessageEventStream, error) {
			model := &ai.Model{ID: "fixture/model", API: ai.APIOpenAICompletions, Provider: "openrouter", BaseURL: "https://openrouter.ai/api/v1", Reasoning: true, Input: ai.InputModalities{ai.InputText}}
			return StreamOpenAICompletionsWithOptions(ctx, model, userContext, &OpenAICompletionsOptions{StreamOptions: options})
		}},
		{"openai-responses", func(ctx context.Context, options ai.StreamOptions) (ai.AssistantMessageEventStream, error) {
			return StreamOpenAIResponsesWithOptions(ctx, responsesTestModel(), userContext, &OpenAIResponsesOptions{StreamOptions: options})
		}},
		{"anthropic-messages", func(ctx context.Context, options ai.StreamOptions) (ai.AssistantMessageEventStream, error) {
			return StreamAnthropicMessagesWithOptions(ctx, anthropicTestModel(), userContext, &AnthropicMessagesOptions{StreamOptions: options})
		}},
		{"mistral-conversations", func(ctx context.Context, options ai.StreamOptions) (ai.AssistantMessageEventStream, error) {
			return StreamMistralConversationsWithOptions(ctx, mistralTestModel(), userContext, &MistralConversationsOptions{StreamOptions: options})
		}},
		{"openai-codex-responses", func(ctx context.Context, options ai.StreamOptions) (ai.AssistantMessageEventStream, error) {
			model := codexTestModel()
			options.APIKey, options.Transport = &codexToken, &sse
			return StreamOpenAICodexResponsesWithOptions(ctx, &model, userContext, &OpenAICodexResponsesOptions{StreamOptions: options})
		}},
		{"pi-messages", func(ctx context.Context, options ai.StreamOptions) (ai.AssistantMessageEventStream, error) {
			return StreamPiMessagesWithOptions(ctx, piMessagesTestModel("https://gateway.fixture.invalid", nil), piMessagesTestContext(), &PiMessagesOptions{StreamOptions: options})
		}},
		{"google-generative-ai", func(ctx context.Context, options ai.StreamOptions) (ai.AssistantMessageEventStream, error) {
			options.HTTPClient = nil // the adapter uses googleHTTPClient
			return StreamGoogleGenerativeAIWithOptions(ctx, googleTestModel("gemini-2.5-flash"), userContext, &GoogleOptions{StreamOptions: options})
		}},
	}
}

// checkProviderStream drains stream and asserts the contract every consumer
// relies on: exactly one terminal event, last; errors carry a message unless
// the body relayed one verbatim (upstream passes an empty relayed message
// through); a done message is a success, except that pi-messages relays its
// gateway's terminal reason as upstream does; and every event still encodes
// for the session log.
func checkProviderStream(t *testing.T, family string, stream ai.AssistantMessageEventStream, relaysError bool) {
	relaysReason := family == "pi-messages"
	t.Helper()
	terminals := 0
	for event, err := range stream {
		if err != nil {
			t.Fatalf("%s: stream yielded error %v", family, err)
		}
		if terminals > 0 {
			t.Fatalf("%s: event %T after the terminal event", family, event)
		}
		if _, err := ai.MarshalAssistantMessageEvent(event); err != nil {
			t.Fatalf("%s: %T does not encode: %v", family, event, err)
		}
		switch typed := event.(type) {
		case ai.DoneEvent:
			terminals++
			if typed.Message == nil || typed.Message.StopReason != typed.Reason {
				t.Fatalf("%s: done reason %q disagrees with message %#v", family, typed.Reason, typed.Message)
			}
			if relaysReason {
				continue
			}
			switch typed.Reason {
			case ai.StopReasonStop, ai.StopReasonLength, ai.StopReasonToolUse:
			default:
				t.Fatalf("%s: done with reason %q", family, typed.Reason)
			}
		case ai.ErrorEvent:
			terminals++
			if typed.Error == nil || typed.Error.StopReason != typed.Reason {
				t.Fatalf("%s: error reason %q disagrees with message %#v", family, typed.Reason, typed.Error)
			}
			if !relaysReason && typed.Reason != ai.StopReasonError && typed.Reason != ai.StopReasonAborted {
				t.Fatalf("%s: error event with reason %q", family, typed.Reason)
			}
			if !relaysError && (typed.Error.ErrorMessage == nil || *typed.Error.ErrorMessage == "") {
				t.Fatalf("%s: error event without a message", family)
			}
		}
	}
	if terminals != 1 {
		t.Fatalf("%s: %d terminal events, want 1", family, terminals)
	}
}

func FuzzProviderStreams(f *testing.F) {
	for _, seed := range []string{
		"data: {\"id\":\"c\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\",\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"function\":{\"name\":\"bash\",\"arguments\":\"{\\\"a\\\":\"}}]},\"finish_reason\":null}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n",
		"data: {\"choices\":[{\"delta\":{\"reasoning_details\":[{\"type\":\"reasoning.encrypted\",\"data\":\"x\",\"id\":\"r\"}],\"reasoning\":\"think\"}}]}\n\ndata: {\"choices\":[{\"finish_reason\":\"error\",\"native_finish_reason\":\"x\"}]}\n\n",
		"data: {\"error\":{\"message\":\"overloaded\"}}\n\n",
		"data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\"}}\n\ndata: {\"type\":\"response.output_item.added\",\"output_index\":0,\"item\":{\"type\":\"function_call\",\"id\":\"fc\",\"call_id\":\"c\",\"name\":\"bash\",\"arguments\":\"\"}}\n\ndata: {\"type\":\"response.function_call_arguments.delta\",\"output_index\":0,\"delta\":\"{\\\"x\\\"\"}\n\ndata: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":{\"type\":\"function_call\",\"id\":\"fc\",\"call_id\":\"c\",\"name\":\"bash\",\"arguments\":\"{}\"}}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"status\":\"completed\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\n",
		"data: {\"type\":\"response.output_item.added\",\"output_index\":0,\"item\":{\"type\":\"reasoning\",\"id\":\"rs\"}}\n\ndata: {\"type\":\"response.reasoning_summary_text.delta\",\"output_index\":0,\"delta\":\"t\"}\n\ndata: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"server_error\",\"message\":\"boom\"}}}\n\n",
		"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"usage\":{\"input_tokens\":1}}}\n\nevent: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"t\",\"name\":\"bash\",\"input\":{}}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"a\\\":1\"}}\n\nevent: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\"},\"usage\":{\"output_tokens\":4}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
		"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"thinking\",\"thinking\":\"\"}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"s\"}}\n\nevent: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"Overloaded\"}}\n\n",
		"event: error\ndata:\n\n",
		"data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"hi\",\"thought\":true,\"thoughtSignature\":\"c2ln\"},{\"functionCall\":{\"name\":\"bash\",\"args\":{\"a\":1}}}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":2}}\n\n",
		"data: {\"type\":\"start\"}\n\ndata: {\"type\":\"text_delta\",\"contentIndex\":0,\"delta\":\"x\"}\n\ndata: {\"type\":\"done\",\"reason\":\"stop\"}\n\n",
		"data: {\"type\":\"error\",\"reason\":\"error\",\"errorMessage\":\"\"}\n\n",
		"data: {\"type\":\"text_start\",\"contentIndex\":-1}\n\ndata: {\"type\":\"toolcall_start\",\"contentIndex\":0,\"id\":\"c\",\"toolName\":\"t\"}\n\n",
		"data: {\"id\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"content\":[{\"type\":\"thinking\",\"thinking\":[{\"type\":\"text\",\"text\":\"t\"}]}]},\"finish_reason\":null}]}\n\n",
		"data: {\"choices\":[{\"delta\":{\"content\":\"partial",
		"",
	} {
		f.Add([]byte(seed))
	}
	previousGoogle := googleHTTPClient
	googleHTTPClient = fuzzBodyClient
	f.Cleanup(func() { googleHTTPClient = previousGoogle })
	families := fuzzProviderFamilies()
	f.Fuzz(func(t *testing.T, body []byte) {
		ctx := context.WithValue(context.Background(), fuzzBodyKey{}, body)
		key := "fuzz-key"
		retries := 0
		for _, family := range families {
			started := time.Now()
			stream, err := family.stream(ctx, ai.StreamOptions{APIKey: &key, HTTPClient: fuzzBodyClient, MaxRetries: &retries})
			if err != nil {
				t.Fatalf("%s: %v", family.name, err)
			}
			checkProviderStream(t, family.name, stream, bytes.Contains(body, []byte("rror")))
			if elapsed := time.Since(started); elapsed > 5*time.Second {
				t.Fatalf("%s: a %d-byte stream took %s", family.name, len(body), elapsed)
			}
		}
	})
}
