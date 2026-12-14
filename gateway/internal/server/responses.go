package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"codearts2api/internal/apierr"
	"codearts2api/internal/codearts"
	"codearts2api/internal/protocol"
	"codearts2api/internal/registry"
)

// handleCodexResponses bridges OpenAI Responses API (/v1/responses) used by Codex CLI & Desktop App
// onto CodeArts' OpenAI-compatible Chat Completions backend with:
//   - Full tool translation: function, custom (e.g. apply_patch), local_shell, and shell tools
//   - Full multi-turn tool call & output history (including array-shaped function_call_output)
//   - Leading system/developer merging + mid-conversation developer compatibility
//   - Real-time upstream SSE streaming (with reasoning, text, and tool call deltas + sequence_number)
//   - Codex-only unknown model fallback (keeps Claude Code / DSH isolated)
func (s *Server) handleCodexResponses(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed", "invalid_request_error")
		return
	}
	start := time.Now()

	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "读取请求体失败: "+err.Error(), "invalid_request_error")
		return
	}

	var body map[string]any
	if err := json.Unmarshal(rawBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json body", "invalid_request_error")
		return
	}

	settings := s.Store.Settings()
	reqModel := strings.TrimSpace(strAny(body["model"]))
	if reqModel == "" {
		codexProfile := s.getSwitchProfiles().Codex
		if codexProfile.Model != "" {
			reqModel = codexProfile.Model
		} else {
			reqModel = settings.DefaultModel
		}
	} else if settings.ForceModel == "" {
		// If Codex Desktop sends a built-in OpenAI slug (e.g. gpt-6.2-sol, gpt-5.6-sol) that is not
		// a CodeArts model or explicit alias, transparently route it to the user's selected Codex
		// CodeArts model without requiring global force_model (keeping Claude Code / DSH isolated).
		if _, ok := s.Reg.Resolve(reqModel, settings.ModelAliases); !ok {
			codexProfile := s.getSwitchProfiles().Codex
			if codexProfile.ShouldFallbackUnknownModel() {
				fallback := strings.TrimSpace(codexProfile.Model)
				if fallback == "" {
					fallback = settings.DefaultModel
				}
				if fallback != "" {
					reqModel = fallback
				}
			}
		}
	}

	model, err := s.resolveModel(settings, reqModel)
	if err != nil {
		writeErr(w, apierr.From(err).Status, err.Error(), "invalid_request_error")
		return
	}
	if !settings.AllowCreditModels {
		writeErr(w, http.StatusForbidden,
			"模型 "+model.ID+" 会真实消耗积分，当前已在控制台关闭。如需使用请开启「允许计费模型」。",
			"invalid_request_error")
		return
	}

	stream, _ := body["stream"].(bool)
	tools, toolKinds := convertResponsesTools(body)
	messages := protocol.SanitizeOpenAIMessages(convertResponsesInputToMessages(body))
	if len(messages) == 0 {
		writeErr(w, http.StatusBadRequest, "input 不能为空", "invalid_request_error")
		return
	}

	chatPayload := map[string]any{
		"model":    model.ID,
		"messages": messages,
		"stream":   stream,
	}
	if len(tools) > 0 {
		chatPayload["tools"] = tools
		if tc := convertResponsesToolChoice(body["tool_choice"]); tc != nil {
			chatPayload["tool_choice"] = tc
		}
		if ptc, ok := body["parallel_tool_calls"].(bool); ok {
			chatPayload["parallel_tool_calls"] = ptc
		}
	}
	if maxOut, ok := body["max_output_tokens"]; ok {
		chatPayload["max_tokens"] = maxOut
	}
	if temp, ok := body["temperature"]; ok {
		chatPayload["temperature"] = temp
	}
	if topP, ok := body["top_p"]; ok {
		chatPayload["top_p"] = topP
	}

	upBody, err := json.Marshal(chatPayload)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "请求体序列化失败", "api_error")
		return
	}

	key := extractKey(r)
	timeout := time.Duration(settings.RequestTimeout) * time.Second
	if timeout <= 0 {
		timeout = 300 * time.Second
	}
	promptLen := protocol.EstimatePromptLen(upBody)

	if stream {
		s.streamCodexResponses(w, r, upBody, model, toolKinds, key, timeout, start, promptLen)
		return
	}
	s.blockingCodexResponses(w, r, upBody, model, toolKinds, key, timeout, start, promptLen)
}

func (s *Server) blockingCodexResponses(
	w http.ResponseWriter,
	r *http.Request,
	upBody []byte,
	model registry.Model,
	toolKinds map[string]string,
	key string,
	timeout time.Duration,
	start time.Time,
	promptLen int,
) {
	var raw []byte
	acct, err := s.withAccountRetry(r.Context(), timeout, func(ctx context.Context, acct *codearts.Account) error {
		res, err := s.chatOnce(ctx, acct, model, upBody)
		if err != nil {
			return err
		}
		raw = res
		return nil
	})
	if err != nil {
		e := apierr.From(err)
		s.record(key, acct, model.ID, false, e.Status, start, promptLen, 0, err)
		writeErr(w, e.Status, err.Error(), e.OpenAI)
		return
	}

	var chatResp struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				ToolCalls        []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			TotalTokens      int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &chatResp); err != nil {
		s.record(key, acct, model.ID, false, http.StatusBadGateway, start, promptLen, 0, err)
		writeErr(w, http.StatusBadGateway, "上游响应格式解析失败", "api_error")
		return
	}

	respID := normalizeRespID(chatResp.ID)
	respModel := chatResp.Model
	if respModel == "" {
		respModel = model.ID
	}
	createdAt := time.Now().Unix()

	var content, reasoning string
	var calls []responsesToolCall
	if len(chatResp.Choices) > 0 {
		msg := chatResp.Choices[0].Message
		content = msg.Content
		reasoning = msg.ReasoningContent
		for _, tc := range msg.ToolCalls {
			calls = append(calls, responsesToolCall{
				id:   ensureCallID(tc.ID),
				name: tc.Function.Name,
				args: tc.Function.Arguments,
			})
		}
	}

	var output []map[string]any
	if reasoning != "" {
		output = append(output, map[string]any{
			"id":     "rs_" + respID,
			"type":   "reasoning",
			"status": "completed",
			"summary": []map[string]any{
				{"type": "summary_text", "text": reasoning},
			},
		})
	}
	if content != "" || len(calls) == 0 {
		output = append(output, map[string]any{
			"id":     "msg_" + respID,
			"type":   "message",
			"status": "completed",
			"role":   "assistant",
			"content": []map[string]any{
				{"type": "output_text", "text": content, "annotations": []any{}},
			},
		})
	}
	for _, tc := range calls {
		output = append(output, buildResponsesToolItem(tc, toolKinds))
	}

	outLen := len([]rune(content)) + len([]rune(reasoning))
	inTok := chatResp.Usage.PromptTokens
	if inTok == 0 {
		inTok = promptLen
	}
	outTok := chatResp.Usage.CompletionTokens
	if outTok == 0 {
		outTok = outLen
	}
	totTok := chatResp.Usage.TotalTokens
	if totTok == 0 {
		totTok = inTok + outTok
	}

	finalObj := buildFinalResponseObj(respID, respModel, createdAt, output, content, inTok, outTok, totTok)
	s.record(key, acct, model.ID, false, http.StatusOK, start, promptLen, outLen, nil)
	writeJSON(w, http.StatusOK, finalObj)
}

func (s *Server) streamCodexResponses(
	w http.ResponseWriter,
	r *http.Request,
	upBody []byte,
	model registry.Model,
	toolKinds map[string]string,
	key string,
	timeout time.Duration,
	start time.Time,
	promptLen int,
) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "服务端不支持流式响应", "server_error")
		return
	}

	var (
		started   bool
		outLen    int
		streamErr error
		st        *codexResponsesStream
	)

	acct, err := s.withAccountRetry(r.Context(), timeout, func(ctx context.Context, acct *codearts.Account) error {
		st = newCodexResponsesStream(w, flusher, model.ID, toolKinds, promptLen)
		err := s.streamOnce(ctx, acct, model, upBody, func(chunk []byte) error {
			if !started {
				h := w.Header()
				h.Set("Content-Type", "text/event-stream; charset=utf-8")
				h.Set("Cache-Control", "no-cache")
				h.Set("Connection", "keep-alive")
				h.Set("X-Accel-Buffering", "no")
				h.Set("X-Content-Type-Options", "nosniff")
				w.WriteHeader(http.StatusOK)
				started = true
				st.start()
			}
			n, err := st.consume(chunk)
			outLen += n
			return err
		})
		if err == nil && started {
			st.finish()
		}
		return err
	})
	streamErr = err

	if !started {
		e := apierr.From(err)
		msg := "全部账号均不可用"
		if err != nil {
			msg = err.Error()
		}
		s.record(key, acct, model.ID, true, e.Status, start, promptLen, outLen, err)
		writeErr(w, e.Status, msg, e.OpenAI)
		return
	}

	if streamErr != nil && st != nil {
		st.fail(streamErr)
	}
	s.record(key, acct, model.ID, true, apierr.From(streamErr).Status, start, promptLen, outLen, streamErr)
}

type responsesToolCall struct {
	id   string
	name string
	args string
}

type streamedToolState struct {
	index     int
	id        string
	name      string
	args      strings.Builder
	kind      string
	outIdx    int
	itemAdded bool
}

type codexResponsesStream struct {
	w         http.ResponseWriter
	flusher   http.Flusher
	respID    string
	model     string
	createdAt int64
	toolKinds map[string]string
	seq       int

	outIdx int

	// Reasoning state
	rsOpened bool
	rsClosed bool
	rsOutIdx int
	rsID     string
	rsBuf    strings.Builder

	// Message state
	msgOpened bool
	msgClosed bool
	msgOutIdx int
	msgID     string
	msgBuf    strings.Builder

	// Tool call accumulation (keyed by OpenAI delta tool_calls[i].index)
	toolsByIdx map[int]*streamedToolState
	toolOrder  []int

	outputItems []map[string]any

	inTok  int
	outTok int
	totTok int
}

func newCodexResponsesStream(w http.ResponseWriter, f http.Flusher, model string, toolKinds map[string]string, promptLen int) *codexResponsesStream {
	respID := "resp_" + codearts.RandomHex(12)
	return &codexResponsesStream{
		w:          w,
		flusher:    f,
		respID:     respID,
		model:      model,
		createdAt:  time.Now().Unix(),
		toolKinds:  toolKinds,
		toolsByIdx: make(map[int]*streamedToolState),
		inTok:      promptLen,
	}
}

func (rs *codexResponsesStream) emit(event string, payload map[string]any) {
	payload["type"] = event
	payload["sequence_number"] = rs.seq
	rs.seq++
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(rs.w, "event: %s\ndata: %s\n\n", event, b)
	rs.flusher.Flush()
}

func (rs *codexResponsesStream) start() {
	inProg := map[string]any{
		"id":         rs.respID,
		"object":     "response",
		"created_at": rs.createdAt,
		"status":     "in_progress",
		"model":      rs.model,
		"output":     []any{},
	}
	rs.emit("response.created", map[string]any{"response": inProg})
	rs.emit("response.in_progress", map[string]any{"response": inProg})
}

func (rs *codexResponsesStream) openReasoning() {
	if rs.rsOpened {
		return
	}
	rs.rsOpened = true
	rs.rsOutIdx = rs.outIdx
	rs.outIdx++
	rs.rsID = "rs_" + rs.respID
	rs.emit("response.output_item.added", map[string]any{
		"output_index": rs.rsOutIdx,
		"item": map[string]any{
			"id":      rs.rsID,
			"type":    "reasoning",
			"status":  "in_progress",
			"summary": []any{},
		},
	})
	rs.emit("response.reasoning_summary_part.added", map[string]any{
		"item_id":       rs.rsID,
		"output_index":  rs.rsOutIdx,
		"summary_index": 0,
		"part":          map[string]any{"type": "summary_text", "text": ""},
	})
}

func (rs *codexResponsesStream) closeReasoning() {
	if !rs.rsOpened || rs.rsClosed {
		return
	}
	rs.rsClosed = true
	text := rs.rsBuf.String()
	rs.emit("response.reasoning_summary_text.done", map[string]any{
		"item_id":       rs.rsID,
		"output_index":  rs.rsOutIdx,
		"summary_index": 0,
		"text":          text,
	})
	rs.emit("response.reasoning_summary_part.done", map[string]any{
		"item_id":       rs.rsID,
		"output_index":  rs.rsOutIdx,
		"summary_index": 0,
		"part":          map[string]any{"type": "summary_text", "text": text},
	})
	item := map[string]any{
		"id":     rs.rsID,
		"type":   "reasoning",
		"status": "completed",
		"summary": []map[string]any{
			{"type": "summary_text", "text": text},
		},
	}
	rs.emit("response.output_item.done", map[string]any{
		"output_index": rs.rsOutIdx,
		"item":         item,
	})
	rs.outputItems = append(rs.outputItems, item)
}

func (rs *codexResponsesStream) openMessage() {
	if rs.msgOpened {
		return
	}
	rs.closeReasoning()
	rs.msgOpened = true
	rs.msgOutIdx = rs.outIdx
	rs.outIdx++
	rs.msgID = "msg_" + rs.respID
	rs.emit("response.output_item.added", map[string]any{
		"output_index": rs.msgOutIdx,
		"item": map[string]any{
			"id":      rs.msgID,
			"type":    "message",
			"status":  "in_progress",
			"role":    "assistant",
			"content": []any{},
		},
	})
	rs.emit("response.content_part.added", map[string]any{
		"item_id":       rs.msgID,
		"output_index":  rs.msgOutIdx,
		"content_index": 0,
		"part":          map[string]any{"type": "output_text", "text": "", "annotations": []any{}},
	})
}

func (rs *codexResponsesStream) closeMessage() {
	if !rs.msgOpened || rs.msgClosed {
		return
	}
	rs.msgClosed = true
	text := rs.msgBuf.String()
	rs.emit("response.output_text.done", map[string]any{
		"item_id":       rs.msgID,
		"output_index":  rs.msgOutIdx,
		"content_index": 0,
		"text":          text,
	})
	rs.emit("response.content_part.done", map[string]any{
		"item_id":       rs.msgID,
		"output_index":  rs.msgOutIdx,
		"content_index": 0,
		"part":          map[string]any{"type": "output_text", "text": text, "annotations": []any{}},
	})
	item := map[string]any{
		"id":     rs.msgID,
		"type":   "message",
		"status": "completed",
		"role":   "assistant",
		"content": []map[string]any{
			{"type": "output_text", "text": text, "annotations": []any{}},
		},
	}
	rs.emit("response.output_item.done", map[string]any{
		"output_index": rs.msgOutIdx,
		"item":         item,
	})
	rs.outputItems = append(rs.outputItems, item)
}

func (rs *codexResponsesStream) consume(chunk []byte) (int, error) {
	var c struct {
		Model   string `json:"model"`
		Choices []struct {
			Delta struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				ToolCalls        []struct {
					Index    int    `json:"index"`
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"delta"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			TotalTokens      int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(chunk, &c); err != nil {
		return 0, nil
	}
	if c.Model != "" {
		rs.model = c.Model
	}
	if c.Usage != nil {
		if c.Usage.PromptTokens > 0 {
			rs.inTok = c.Usage.PromptTokens
		}
		if c.Usage.CompletionTokens > 0 {
			rs.outTok = c.Usage.CompletionTokens
		}
		if c.Usage.TotalTokens > 0 {
			rs.totTok = c.Usage.TotalTokens
		}
	}

	n := 0
	for _, ch := range c.Choices {
		if ch.Delta.ReasoningContent != "" {
			rs.openReasoning()
			rs.rsBuf.WriteString(ch.Delta.ReasoningContent)
			rn := len([]rune(ch.Delta.ReasoningContent))
			n += rn
			rs.outTok += rn
			rs.emit("response.reasoning_summary_text.delta", map[string]any{
				"item_id":       rs.rsID,
				"output_index":  rs.rsOutIdx,
				"summary_index": 0,
				"delta":         ch.Delta.ReasoningContent,
			})
		}
		if ch.Delta.Content != "" {
			rs.openMessage()
			rs.msgBuf.WriteString(ch.Delta.Content)
			cn := len([]rune(ch.Delta.Content))
			n += cn
			rs.outTok += cn
			rs.emit("response.output_text.delta", map[string]any{
				"item_id":       rs.msgID,
				"output_index":  rs.msgOutIdx,
				"content_index": 0,
				"delta":         ch.Delta.Content,
			})
		}
		for _, tc := range ch.Delta.ToolCalls {
			rs.closeReasoning()
			rs.closeMessage()
			st, exists := rs.toolsByIdx[tc.Index]
			if !exists {
				st = &streamedToolState{index: tc.Index}
				rs.toolsByIdx[tc.Index] = st
				rs.toolOrder = append(rs.toolOrder, tc.Index)
			}
			if tc.ID != "" {
				st.id = tc.ID
			}
			if tc.Function.Name != "" {
				st.name += tc.Function.Name
				if k, ok := rs.toolKinds[st.name]; ok {
					st.kind = k
				}
			}
			if tc.Function.Arguments != "" {
				st.args.WriteString(tc.Function.Arguments)
				n += len([]rune(tc.Function.Arguments))
			}

			// Standard function tools can stream arguments deltas live once exact name is matched;
			// custom / local_shell / shell tools (and unknown partial names) are emitted cleanly on finish.
			if st.kind == "" && st.name != "" {
				if k, ok := rs.toolKinds[st.name]; ok {
					st.kind = k
				}
			}
			if st.kind == "function" && st.name != "" {
				if !st.itemAdded {
					st.id = ensureCallID(st.id)
					st.outIdx = rs.outIdx
					rs.outIdx++
					st.itemAdded = true
					rs.emit("response.output_item.added", map[string]any{
						"output_index": st.outIdx,
						"item": map[string]any{
							"id":        "fc_" + st.id,
							"type":      "function_call",
							"status":    "in_progress",
							"call_id":   st.id,
							"name":      st.name,
							"arguments": "",
						},
					})
					if buffered := st.args.String(); buffered != "" {
						rs.emit("response.function_call_arguments.delta", map[string]any{
							"item_id":      "fc_" + st.id,
							"output_index": st.outIdx,
							"delta":        buffered,
						})
					}
				} else if tc.Function.Arguments != "" {
					rs.emit("response.function_call_arguments.delta", map[string]any{
						"item_id":      "fc_" + st.id,
						"output_index": st.outIdx,
						"delta":        tc.Function.Arguments,
					})
				}
			}
		}
	}
	return n, nil
}

func (rs *codexResponsesStream) finish() {
	rs.closeReasoning()
	rs.closeMessage()

	// If neither message nor tool calls arrived, emit an empty completed message item.
	if !rs.msgOpened && len(rs.toolOrder) == 0 {
		rs.openMessage()
		rs.closeMessage()
	}

	sort.Ints(rs.toolOrder)
	for _, idx := range rs.toolOrder {
		st := rs.toolsByIdx[idx]
		st.id = ensureCallID(st.id)
		if st.kind == "" {
			if k, ok := rs.toolKinds[st.name]; ok {
				st.kind = k
			} else {
				st.kind = "function"
			}
		}
		rawArgs := st.args.String()
		item := buildResponsesToolItem(responsesToolCall{
			id:   st.id,
			name: st.name,
			args: rawArgs,
		}, rs.toolKinds)

		switch st.kind {
		case "custom":
			outIdx := rs.outIdx
			rs.outIdx++
			itemID := strAny(item["id"])
			inputStr := strAny(item["input"])
			rs.emit("response.output_item.added", map[string]any{
				"output_index": outIdx,
				"item": map[string]any{
					"id":      itemID,
					"type":    "custom_tool_call",
					"status":  "in_progress",
					"call_id": st.id,
					"name":    st.name,
					"input":   "",
				},
			})
			if inputStr != "" {
				rs.emit("response.custom_tool_call_input.delta", map[string]any{
					"item_id":      itemID,
					"output_index": outIdx,
					"delta":        inputStr,
				})
			}
			rs.emit("response.custom_tool_call_input.done", map[string]any{
				"item_id":      itemID,
				"output_index": outIdx,
				"input":        inputStr,
			})
			rs.emit("response.output_item.done", map[string]any{
				"output_index": outIdx,
				"item":         item,
			})
		case "local_shell", "shell":
			outIdx := rs.outIdx
			rs.outIdx++
			rs.emit("response.output_item.added", map[string]any{
				"output_index": outIdx,
				"item":         item,
			})
			rs.emit("response.output_item.done", map[string]any{
				"output_index": outIdx,
				"item":         item,
			})
		default:
			argsNorm := strAny(item["arguments"])
			itemID := strAny(item["id"])
			if !st.itemAdded {
				st.outIdx = rs.outIdx
				rs.outIdx++
				st.itemAdded = true
				rs.emit("response.output_item.added", map[string]any{
					"output_index": st.outIdx,
					"item": map[string]any{
						"id":        itemID,
						"type":      "function_call",
						"status":    "in_progress",
						"call_id":   st.id,
						"name":      st.name,
						"arguments": "",
					},
				})
				if argsNorm != "" {
					rs.emit("response.function_call_arguments.delta", map[string]any{
						"item_id":      itemID,
						"output_index": st.outIdx,
						"delta":        argsNorm,
					})
				}
			}
			rs.emit("response.function_call_arguments.done", map[string]any{
				"item_id":      itemID,
				"output_index": st.outIdx,
				"arguments":    argsNorm,
			})
			rs.emit("response.output_item.done", map[string]any{
				"output_index": st.outIdx,
				"item":         item,
			})
		}
		rs.outputItems = append(rs.outputItems, item)
	}

	totTok := rs.totTok
	if totTok == 0 {
		totTok = rs.inTok + rs.outTok
	}
	finalObj := buildFinalResponseObj(
		rs.respID,
		rs.model,
		rs.createdAt,
		rs.outputItems,
		rs.msgBuf.String(),
		rs.inTok,
		rs.outTok,
		totTok,
	)
	rs.emit("response.completed", map[string]any{"response": finalObj})
}

func (rs *codexResponsesStream) fail(err error) {
	e := apierr.From(err)
	rs.emit("response.failed", map[string]any{
		"response": map[string]any{
			"id":         rs.respID,
			"object":     "response",
			"created_at": rs.createdAt,
			"status":     "failed",
			"model":      rs.model,
			"error": map[string]any{
				"code":    e.OpenAI,
				"message": err.Error(),
			},
			"output": rs.outputItems,
		},
	})
}

func buildFinalResponseObj(
	respID, model string,
	createdAt int64,
	output []map[string]any,
	outputText string,
	inTok, outTok, totTok int,
) map[string]any {
	if output == nil {
		output = []map[string]any{}
	}
	return map[string]any{
		"id":          respID,
		"object":      "response",
		"created_at":  createdAt,
		"status":      "completed",
		"model":       model,
		"output":      output,
		"output_text": outputText,
		"usage": map[string]any{
			"input_tokens": inTok,
			"input_tokens_details": map[string]int{
				"cached_tokens": 0,
			},
			"output_tokens": outTok,
			"output_tokens_details": map[string]int{
				"reasoning_tokens": 0,
			},
			"total_tokens": totTok,
		},
	}
}

func normalizeRespID(chatID string) string {
	trimmed := strings.TrimPrefix(strings.TrimSpace(chatID), "chatcmpl-")
	if trimmed == "" {
		trimmed = codearts.RandomHex(12)
	}
	return "resp_" + trimmed
}

func ensureCallID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "call_" + codearts.RandomHex(12)
	}
	return id
}

func buildResponsesToolItem(tc responsesToolCall, toolKinds map[string]string) map[string]any {
	callID := ensureCallID(tc.id)
	kind := toolKinds[tc.name]
	switch kind {
	case "custom":
		return map[string]any{
			"id":      "ctc_" + callID,
			"type":    "custom_tool_call",
			"status":  "completed",
			"call_id": callID,
			"name":    tc.name,
			"input":   unwrapCustomToolInput(tc.args),
		}
	case "local_shell":
		return map[string]any{
			"id":      "lsc_" + callID,
			"type":    "local_shell_call",
			"status":  "completed",
			"call_id": callID,
			"action":  parseLocalShellAction(tc.args),
		}
	case "shell":
		return map[string]any{
			"id":      "shc_" + callID,
			"type":    "shell_call",
			"status":  "completed",
			"call_id": callID,
			"action":  parseShellAction(tc.args),
		}
	default:
		args := strings.TrimSpace(tc.args)
		if args == "" {
			args = "{}"
		}
		return map[string]any{
			"id":        "fc_" + callID,
			"type":      "function_call",
			"status":    "completed",
			"call_id":   callID,
			"name":      tc.name,
			"arguments": args,
		}
	}
}

// unwrapCustomToolInput extracts the raw text payload from a JSON-wrapped custom tool call
// (e.g. apply_patch called via Chat Completions function schema {"input": "*** Begin Patch..."}).
func unwrapCustomToolInput(rawArgs string) string {
	trimmed := strings.TrimSpace(rawArgs)
	if trimmed == "" {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		// Model already produced raw non-JSON text payload (e.g. direct patch text)
		return rawArgs
	}
	for _, key := range []string{"input", "patch", "content", "text", "value"} {
		if s, ok := obj[key].(string); ok {
			return s
		}
	}
	if len(obj) == 1 {
		for _, v := range obj {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	return rawArgs
}

func parseLocalShellAction(rawArgs string) map[string]any {
	action := map[string]any{
		"type":    "exec",
		"command": []string{},
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(rawArgs), &obj); err != nil {
		if s := strings.TrimSpace(rawArgs); s != "" {
			action["command"] = []string{s}
		}
		return action
	}
	if cmd := toStringSlice(obj["command"]); len(cmd) > 0 {
		action["command"] = cmd
	} else if cmds := toStringSlice(obj["commands"]); len(cmds) > 0 {
		action["command"] = cmds
	}
	if wd := strAny(obj["working_directory"]); wd != "" {
		action["working_directory"] = wd
	}
	if tms, ok := obj["timeout_ms"]; ok && tms != nil {
		action["timeout_ms"] = tms
	}
	return action
}

func parseShellAction(rawArgs string) map[string]any {
	action := map[string]any{
		"commands": []string{},
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(rawArgs), &obj); err != nil {
		if s := strings.TrimSpace(rawArgs); s != "" {
			action["commands"] = []string{s}
		}
		return action
	}
	if cmds := toStringSlice(obj["commands"]); len(cmds) > 0 {
		action["commands"] = cmds
	} else if cmd := toStringSlice(obj["command"]); len(cmd) > 0 {
		action["commands"] = cmd
	}
	if tms, ok := obj["timeout_ms"]; ok && tms != nil {
		action["timeout_ms"] = tms
	}
	if mol, ok := obj["max_output_length"]; ok && mol != nil {
		action["max_output_length"] = mol
	}
	return action
}

func toStringSlice(v any) []string {
	switch x := v.(type) {
	case string:
		if strings.TrimSpace(x) != "" {
			return []string{x}
		}
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, it := range x {
			if s, ok := it.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func convertResponsesInputToMessages(body map[string]any) []map[string]any {
	var systemParts []string
	if inst, ok := body["instructions"].(string); ok && strings.TrimSpace(inst) != "" {
		systemParts = append(systemParts, strings.TrimSpace(inst))
	}

	var messages []map[string]any
	sawNonSystem := false
	flushSystem := func() {
		if len(systemParts) > 0 {
			messages = append(messages, map[string]any{
				"role":    "system",
				"content": strings.Join(systemParts, "\n\n"),
			})
			systemParts = nil
		}
	}

	if text, ok := body["input"].(string); ok && strings.TrimSpace(text) != "" {
		flushSystem()
		messages = append(messages, map[string]any{"role": "user", "content": strings.TrimSpace(text)})
		return messages
	}
	items, ok := body["input"].([]any)
	if !ok {
		flushSystem()
		return messages
	}

	var pendingCalls []map[string]any
	flushCalls := func() {
		if len(pendingCalls) == 0 {
			return
		}
		flushSystem()
		if len(messages) > 0 && messages[len(messages)-1]["role"] == "assistant" {
			existing, _ := messages[len(messages)-1]["tool_calls"].([]map[string]any)
			messages[len(messages)-1]["tool_calls"] = append(existing, pendingCalls...)
		} else {
			messages = append(messages, map[string]any{
				"role":       "assistant",
				"content":    "",
				"tool_calls": pendingCalls,
			})
		}
		pendingCalls = nil
	}

	for _, raw := range items {
		if s, ok := raw.(string); ok {
			flushCalls()
			flushSystem()
			sawNonSystem = true
			messages = append(messages, map[string]any{"role": "user", "content": s})
			continue
		}
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		typ := strAny(m["type"])
		if typ == "reasoning" {
			continue
		}

		// Tool call history items (assistant side)
		switch typ {
		case "function_call":
			name := strAny(m["name"])
			callID := ensureCallID(firstNonEmpty(strAny(m["call_id"]), strAny(m["id"])))
			args := strAny(m["arguments"])
			if strings.TrimSpace(args) == "" {
				args = "{}"
			}
			if name != "" {
				sawNonSystem = true
				pendingCalls = append(pendingCalls, map[string]any{
					"id":   callID,
					"type": "function",
					"function": map[string]any{
						"name":      name,
						"arguments": args,
					},
				})
			}
			continue
		case "custom_tool_call":
			name := strAny(m["name"])
			callID := ensureCallID(firstNonEmpty(strAny(m["call_id"]), strAny(m["id"])))
			rawInput := extractToolOutputText(m["input"])
			wrapped, _ := json.Marshal(map[string]string{"input": rawInput})
			if name != "" {
				sawNonSystem = true
				pendingCalls = append(pendingCalls, map[string]any{
					"id":   callID,
					"type": "function",
					"function": map[string]any{
						"name":      name,
						"arguments": string(wrapped),
					},
				})
			}
			continue
		case "local_shell_call":
			callID := ensureCallID(firstNonEmpty(strAny(m["call_id"]), strAny(m["id"])))
			actionJSON, _ := json.Marshal(m["action"])
			if len(actionJSON) == 0 || string(actionJSON) == "null" {
				actionJSON = []byte("{}")
			}
			sawNonSystem = true
			pendingCalls = append(pendingCalls, map[string]any{
				"id":   callID,
				"type": "function",
				"function": map[string]any{
					"name":      "local_shell",
					"arguments": string(actionJSON),
				},
			})
			continue
		case "shell_call":
			callID := ensureCallID(firstNonEmpty(strAny(m["call_id"]), strAny(m["id"])))
			actionJSON, _ := json.Marshal(m["action"])
			if len(actionJSON) == 0 || string(actionJSON) == "null" {
				actionJSON = []byte("{}")
			}
			sawNonSystem = true
			pendingCalls = append(pendingCalls, map[string]any{
				"id":   callID,
				"type": "function",
				"function": map[string]any{
					"name":      "shell",
					"arguments": string(actionJSON),
				},
			})
			continue
		}

		flushCalls()

		// Tool output history items (tool side)
		switch typ {
		case "function_call_output", "custom_tool_call_output", "local_shell_call_output", "shell_call_output":
			callID := strAny(m["call_id"])
			outStr := extractToolOutputText(m["output"])
			flushSystem()
			sawNonSystem = true
			messages = append(messages, map[string]any{
				"role":         "tool",
				"tool_call_id": callID,
				"content":      outStr,
			})
			continue
		}

		// Standard message item
		role := strAny(m["role"])
		content := extractResponsesMessageContent(m["content"])
		if content == nil {
			continue
		}
		if role == "system" || role == "developer" {
			text := extractAnyText(m["content"])
			if strings.TrimSpace(text) == "" {
				continue
			}
			if !sawNonSystem {
				// Merge leading instructions + developer/system into a single leading system message
				systemParts = append(systemParts, strings.TrimSpace(text))
			} else {
				// Mid-conversation developer/system updates (e.g. Codex skills / permission changes)
				// are converted to user messages so strict OpenAI-compatible models don't reject them.
				flushSystem()
				messages = append(messages, map[string]any{
					"role":    "user",
					"content": "[Developer Instructions]\n" + strings.TrimSpace(text),
				})
			}
			continue
		}
		flushSystem()
		sawNonSystem = true
		if role != "assistant" {
			role = "user"
		}
		messages = append(messages, map[string]any{"role": role, "content": content})
	}
	flushCalls()
	flushSystem()
	return messages
}

// convertResponsesTools translates OpenAI Responses API tools into OpenAI Chat Completions tools
// and returns a map of tool name -> original Responses tool kind ("function", "custom", "local_shell", "shell").
func convertResponsesTools(body map[string]any) ([]map[string]any, map[string]string) {
	rawTools, ok := body["tools"].([]any)
	if !ok {
		return nil, nil
	}
	var out []map[string]any
	kinds := make(map[string]string, len(rawTools))

	for _, rt := range rawTools {
		m, ok := rt.(map[string]any)
		if !ok {
			continue
		}
		typ := strAny(m["type"])
		switch typ {
		case "function":
			var name, desc string
			var params any
			if fnMap, ok := m["function"].(map[string]any); ok {
				name = strAny(fnMap["name"])
				desc = strAny(fnMap["description"])
				params = fnMap["parameters"]
			} else {
				name = strAny(m["name"])
				desc = strAny(m["description"])
				params = m["parameters"]
			}
			if name == "" {
				continue
			}
			fn := map[string]any{
				"name":       name,
				"parameters": normalizeToolParams(params),
			}
			if desc != "" {
				fn["description"] = desc
			}
			out = append(out, map[string]any{"type": "function", "function": fn})
			kinds[name] = "function"

		case "custom":
			// Codex's freeform custom tools (most importantly `apply_patch` for creating/editing files).
			name := strAny(m["name"])
			if name == "" {
				continue
			}
			desc := strings.TrimSpace(strAny(m["description"]))
			if desc == "" {
				desc = "Custom tool " + name
			}
			desc += "\nPass the exact raw text payload for this tool in the JSON field \"input\"."
			fn := map[string]any{
				"name":        name,
				"description": desc,
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"input": map[string]any{
							"type":        "string",
							"description": "The exact raw text payload for " + name + ".",
						},
					},
					"required": []string{"input"},
				},
			}
			out = append(out, map[string]any{"type": "function", "function": fn})
			kinds[name] = "custom"

		case "local_shell":
			name := firstNonEmpty(strAny(m["name"]), "local_shell")
			fn := map[string]any{
				"name":        name,
				"description": "Execute a local shell command on the user's machine.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"command": map[string]any{
							"type":        "array",
							"items":       map[string]any{"type": "string"},
							"description": "Command and arguments array to execute.",
						},
						"working_directory": map[string]any{
							"type":        "string",
							"description": "Optional working directory.",
						},
						"timeout_ms": map[string]any{
							"type":        "integer",
							"description": "Optional timeout in milliseconds.",
						},
					},
					"required": []string{"command"},
				},
			}
			out = append(out, map[string]any{"type": "function", "function": fn})
			kinds[name] = "local_shell"

		case "shell":
			name := firstNonEmpty(strAny(m["name"]), "shell")
			fn := map[string]any{
				"name":        name,
				"description": "Run one or more shell commands in the workspace.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"commands": map[string]any{
							"type":        "array",
							"items":       map[string]any{"type": "string"},
							"description": "List of shell commands to execute.",
						},
						"timeout_ms": map[string]any{
							"type":        "integer",
							"description": "Optional timeout in milliseconds.",
						},
						"max_output_length": map[string]any{
							"type":        "integer",
							"description": "Optional max output length.",
						},
					},
					"required": []string{"commands"},
				},
			}
			out = append(out, map[string]any{"type": "function", "function": fn})
			kinds[name] = "shell"
		}
	}
	return out, kinds
}

func normalizeToolParams(params any) any {
	if params == nil {
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	if pm, ok := params.(map[string]any); ok {
		if pm["type"] == "object" {
			if _, hasProps := pm["properties"]; !hasProps {
				cloned := make(map[string]any, len(pm)+1)
				for k, v := range pm {
					cloned[k] = v
				}
				cloned["properties"] = map[string]any{}
				return cloned
			}
		}
	}
	return params
}

func convertResponsesToolChoice(raw any) any {
	if raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case string:
		switch v {
		case "auto", "none", "required":
			return v
		}
	case map[string]any:
		typ := strAny(v["type"])
		switch typ {
		case "auto", "none", "required":
			return typ
		case "function", "custom":
			if name := strAny(v["name"]); name != "" {
				return map[string]any{
					"type":     "function",
					"function": map[string]any{"name": name},
				}
			}
		case "local_shell":
			return map[string]any{
				"type":     "function",
				"function": map[string]any{"name": firstNonEmpty(strAny(v["name"]), "local_shell")},
			}
		case "shell":
			return map[string]any{
				"type":     "function",
				"function": map[string]any{"name": firstNonEmpty(strAny(v["name"]), "shell")},
			}
		}
	}
	return nil
}

// extractResponsesMessageContent preserves multimodal input_image parts when present,
// and flattens pure-text messages into a plain string for maximum upstream compatibility.
func extractResponsesMessageContent(v any) any {
	if s, ok := v.(string); ok {
		if s == "" {
			return nil
		}
		return s
	}
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	hasImage := false
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok && m["type"] == "input_image" {
			hasImage = true
			break
		}
	}
	if !hasImage {
		text := extractAnyText(arr)
		if text == "" {
			return nil
		}
		return text
	}
	parts := make([]map[string]any, 0, len(arr))
	for _, it := range arr {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		switch strAny(m["type"]) {
		case "input_image":
			if imgURL := strAny(m["image_url"]); imgURL != "" {
				parts = append(parts, map[string]any{
					"type":      "image_url",
					"image_url": map[string]any{"url": imgURL},
				})
			}
		default:
			if t := strAny(m["text"]); t != "" {
				parts = append(parts, map[string]any{"type": "text", "text": t})
			}
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return parts
}

// extractToolOutputText extracts text from Responses tool outputs whether they are
// plain strings, arrays of content items (e.g. input_text / output_text), shell_call_output arrays,
// or arbitrary JSON objects.
func extractToolOutputText(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var parts []string
		for _, it := range x {
			if s, ok := it.(string); ok {
				parts = append(parts, s)
				continue
			}
			if m, ok := it.(map[string]any); ok {
				if t, ok := m["text"].(string); ok && t != "" {
					parts = append(parts, t)
					continue
				}
				// shell_call_output entries: {stdout, stderr, outcome}
				if _, hasStdout := m["stdout"]; hasStdout {
					var sb strings.Builder
					if so := strAny(m["stdout"]); so != "" {
						sb.WriteString(so)
					}
					if se := strAny(m["stderr"]); se != "" {
						if sb.Len() > 0 {
							sb.WriteString("\n")
						}
						sb.WriteString(se)
					}
					if sb.Len() > 0 {
						parts = append(parts, sb.String())
						continue
					}
				}
			}
			if b, err := json.Marshal(it); err == nil {
				parts = append(parts, string(b))
			}
		}
		return strings.Join(parts, "\n")
	default:
		if b, err := json.Marshal(x); err == nil {
			return string(b)
		}
		return ""
	}
}

func extractAnyText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if arr, ok := v.([]any); ok {
		var parts []string
		for _, it := range arr {
			if m, ok := it.(map[string]any); ok {
				if t, ok := m["text"].(string); ok && t != "" {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func strAny(v any) string {
	s, _ := v.(string)
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
