// Package meko is a minimal client for the hosted Meko MCP server.
// There is no local fallback: if Meko fails, every call returns an error.
package meko

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

const (
	DefaultURL = "https://mcp.mekodata.ai/mcp"
	agentID    = "proofmemory:gate"
	timeout    = 30 * time.Second
)

type toolReq struct {
	name string
	args []string
}

var needed = []toolReq{
	{"conversation_create", []string{"agent_id", "datapack_id", "session_id", "title"}},
	{"memory_add", []string{"text", "conversation_id", "agent_id", "datapack_id", "metadata"}},
	{"memory_get_all", []string{"conversation_id", "agent_id", "datapack_id", "promoted", "page", "page_size"}},
	{"memory_promote", []string{"conversation_id", "memory_ids", "agent_id", "datapack_id"}},
	{"knowledgebase_search", []string{"query", "conversation_id", "datapack_id", "agent_id", "limit"}},
	{"conversation_add_message", []string{"conversation_id", "input", "output", "agent_id", "reasoning", "seed", "datapack_id"}},
	{"knowledgebase_upload_document", []string{"filename", "size", "content_hash", "content_head_base64", "conversation_id", "datapack_id"}},
	{"knowledgebase_document_status", []string{"document_key", "conversation_id", "datapack_id"}},
	{"artifact_put", []string{"filename", "content_base64", "content_type", "conversation_id", "datapack_id", "agent_id"}},
}

var (
	eventSep = regexp.MustCompile(`\r?\n\r?\n`)
	lineSep  = regexp.MustCompile(`\r?\n`)
)

// MekoUnavailable indicates that Meko could not be reached, rejected the
// request, returned an unreadable or error response, or lacked configuration.
type MekoUnavailable struct {
	Message string
	status  int
}

func (e *MekoUnavailable) Error() string { return e.Message }

const checkMekoConfig = " Check MEKO_API_KEY and MEKO_DATAPACK_ID. For OAuth recall, supply a fresh mekoAnswer."
const unreadableReply = "Meko sent a reply that could not be read." + checkMekoConfig

func isNullish(v any) bool {
	return v == nil || v == jsjson.Undefined
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0 && !math.IsNaN(x)
	case int:
		return x != 0
	default:
		return v != jsjson.Undefined
	}
}

func objGet(v any, key string) any {
	o, ok := v.(*jsjson.Object)
	if !ok || o == nil {
		return jsjson.Undefined
	}
	return o.Get(key)
}

func jsString(v any) string {
	if v == jsjson.Undefined {
		return "undefined"
	}
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		switch {
		case math.IsNaN(x):
			return "NaN"
		case math.IsInf(x, 1):
			return "Infinity"
		case math.IsInf(x, -1):
			return "-Infinity"
		}
		return jsjson.Stringify(x, 0)
	case int:
		return strconv.Itoa(x)
	case *jsjson.Object:
		if x == nil {
			return "null"
		}
		return "[object Object]"
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			if !isNullish(item) {
				parts[i] = jsString(item)
			}
		}
		return strings.Join(parts, ",")
	default:
		return fmt.Sprint(v)
	}
}

func jsNumber(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case bool:
		if x {
			return 1
		}
		return 0
	case nil:
		return 0
	case string:
		return jsjson.NumberFromString(x)
	case []any:
		return jsjson.NumberFromString(jsString(x))
	default:
		return math.NaN()
	}
}

func isJSSpace(r rune) bool {
	return r == '\ufeff' || (unicode.IsSpace(r) && r != '\u0085')
}

// CheckMekoError checks whether a tool response or search answer signals failure.
func CheckMekoError(name string, value any, isError bool, text string) error {
	return checkMekoError(name, value, isError, text, jsjson.TrimSpace(os.Getenv("MEKO_API_KEY")))
}

func remoteError(prefix, message, key string) error {
	if key != "" {
		message = strings.ReplaceAll(message, key, "[REDACTED]")
	}
	return &MekoUnavailable{Message: prefix + jsjson.Prefix(message, 300)}
}

func checkMekoError(name string, value any, isError bool, text, key string) error {
	status := objGet(value, "status")
	failed := isError ||
		truthy(objGet(value, "isError")) ||
		truthy(objGet(value, "error")) ||
		objGet(value, "success") == false ||
		objGet(value, "ok") == false ||
		status == "error" ||
		status == "failed"
	if !failed {
		return nil
	}
	detail := objGet(value, "detail")
	if isNullish(detail) {
		detail = objGet(objGet(value, "error"), "message")
	}
	if isNullish(detail) {
		detail = objGet(value, "error")
	}
	if isNullish(detail) {
		detail = objGet(value, "message")
	}
	if isNullish(detail) {
		if content, ok := objGet(value, "content").([]any); ok && len(content) > 0 {
			detail = objGet(content[0], "text")
		}
	}
	if isNullish(detail) {
		detail = text
	}
	message := "Meko reported an error"
	if truthy(detail) {
		message = jsString(detail)
	}
	return remoteError(name+" failed: ", message, key)
}

// Meko may reword a memory. It must still name its receipt, or recall could not find it.
func matchesMemory(row *jsjson.Object, text, receiptID, receiptHash string) bool {
	if row == nil || !truthy(row.Get("id")) {
		return false
	}
	if row.Get("data") == text || row.Get("chunk_text") == text {
		return true
	}
	body := row.Get("data")
	if isNullish(body) {
		body = row.Get("chunk_text")
	}
	if !strings.Contains(jsString(body), receiptID) {
		return false
	}
	metadata := row.Get("metadata")
	if raw, ok := metadata.(string); ok {
		parsed, err := jsjson.Parse(raw)
		if err != nil {
			return false
		}
		metadata = parsed
	}
	return objGet(metadata, "receiptHash") == receiptHash
}

// Client speaks MCP over HTTP(S) to a Meko server.
type Client struct {
	url          string
	key          string
	datapack     string
	session      string
	ready        bool
	nextID       int
	conversation string
	httpClient   *http.Client
}

// New constructs a Meko client. An empty url uses DefaultURL.
func New(key, datapack, url string) *Client {
	if url == "" {
		url = DefaultURL
	}
	return &Client{
		url:        url,
		key:        key,
		datapack:   datapack,
		nextID:     1,
		httpClient: &http.Client{CheckRedirect: checkRedirect},
	}
}

// Never follow a redirect. A 307 or 308 would send the request body elsewhere.
func checkRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

func (c *Client) DatapackID() string {
	return c.datapack
}

// FromEnvironment builds a client using MEKO_API_KEY and MEKO_DATAPACK_ID.
func FromEnvironment() (*Client, error) {
	key := jsjson.TrimSpace(os.Getenv("MEKO_API_KEY"))
	datapack := jsjson.TrimSpace(os.Getenv("MEKO_DATAPACK_ID"))
	if key == "" || datapack == "" {
		return nil, &MekoUnavailable{Message: "Set MEKO_API_KEY and MEKO_DATAPACK_ID in the environment or .env"}
	}
	return New(key, datapack, DefaultURL), nil
}

func readEvents(text string) ([]any, error) {
	var messages []any
	for _, event := range eventSep.Split(text, -1) {
		var dataLines []string
		for _, line := range lineSep.Split(event, -1) {
			if strings.HasPrefix(line, "data:") {
				dataLines = append(dataLines, strings.TrimLeftFunc(line[5:], isJSSpace))
			}
		}
		data := strings.Join(dataLines, "\n")
		if data != "" {
			parsed, err := jsjson.Parse(data)
			if err != nil {
				return nil, err
			}
			messages = append(messages, parsed)
		}
	}
	return messages, nil
}

func (c *Client) send(body *jsjson.Object) (*jsjson.Object, error) {
	payload := jsjson.Stringify(body, 0)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, strings.NewReader(payload))
	if err != nil {
		return nil, remoteError("Meko did not answer: ", err.Error(), c.key)
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("User-Agent", "proofmemory/0.1")
	if c.session != "" {
		req.Header.Set("Mcp-Session-Id", c.session)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, remoteError("Meko did not answer: ", err.Error(), c.key)
	}
	defer resp.Body.Close()
	if values := resp.Header.Values("Mcp-Session-Id"); len(values) > 0 {
		c.session = strings.Join(values, ", ")
	}
	status := resp.StatusCode
	contentType := resp.Header.Get("Content-Type")
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (8<<20)+1))
	if err != nil {
		return nil, remoteError("Meko did not answer: ", err.Error(), c.key)
	}
	if len(raw) > 8<<20 {
		return nil, &MekoUnavailable{Message: "Meko response body exceeds 8 MiB"}
	}
	text := strings.TrimPrefix(jsjson.DecodeBytes(raw), "\ufeff")
	if status == 401 || status == 403 {
		return nil, &MekoUnavailable{Message: fmt.Sprintf("Meko refused the key (HTTP %d).", status) + checkMekoConfig, status: status}
	}
	if status < 200 || status > 299 {
		return nil, &MekoUnavailable{Message: fmt.Sprintf("Meko answered HTTP %d.", status) + checkMekoConfig, status: status}
	}
	reqID := body.Get("id")
	if reqID == jsjson.Undefined {
		return jsjson.New(), nil
	}
	var messages []any
	if strings.Contains(contentType, "text/event-stream") {
		messages, err = readEvents(text)
	} else {
		var single any
		single, err = jsjson.Parse(text)
		if err == nil {
			messages = []any{single}
		}
	}
	if err == nil {
		for _, message := range messages {
			if reply, ok := message.(*jsjson.Object); ok && reply != nil && reply.Get("id") == reqID {
				return reply, nil
			}
		}
	}
	return nil, &MekoUnavailable{Message: unreadableReply}
}

func (c *Client) request(method string, params *jsjson.Object) (*jsjson.Object, error) {
	id := float64(c.nextID)
	c.nextID++
	reply, err := c.send(jsjson.New("jsonrpc", "2.0", "id", id, "method", method, "params", params))
	if err != nil {
		return nil, err
	}
	if truthy(reply.Get("error")) {
		msg := jsString(objGet(reply.Get("error"), "message"))
		return nil, remoteError("Meko error: ", msg, c.key)
	}
	result, ok := reply.Get("result").(*jsjson.Object)
	if !ok || result == nil {
		return nil, &MekoUnavailable{Message: unreadableReply}
	}
	return result, nil
}

func (c *Client) connect() error {
	if c.ready {
		return nil
	}
	params := jsjson.New(
		"protocolVersion", "2025-06-18",
		"capabilities", jsjson.New(),
		"clientInfo", jsjson.New("name", "proofmemory", "version", "0.1.0"),
	)
	if _, err := c.request("initialize", params); err != nil {
		return err
	}
	if _, err := c.send(jsjson.New("jsonrpc", "2.0", "method", "notifications/initialized")); err != nil {
		return err
	}
	c.ready = true
	return nil
}

func (c *Client) call(name string, args *jsjson.Object, beforeSend func() error) (any, error) {
	if err := c.connect(); err != nil {
		return nil, err
	}
	if beforeSend != nil {
		if err := beforeSend(); err != nil {
			return nil, err
		}
	}
	merged := jsjson.New()
	if args != nil {
		for _, k := range args.Keys(false) {
			merged.Set(k, args.Get(k))
		}
	}
	merged.Set("datapack_id", c.datapack)
	merged.Set("agent_id", agentID)
	result, err := c.request("tools/call", jsjson.New("name", name, "arguments", merged))
	if err != nil {
		return nil, err
	}
	text := ""
	if raw := result.Get("content"); !isNullish(raw) {
		content, ok := raw.([]any)
		if !ok {
			return nil, &MekoUnavailable{Message: unreadableReply}
		}
		for _, part := range content {
			if part == nil {
				return nil, &MekoUnavailable{Message: unreadableReply}
			}
			if objGet(part, "type") == "text" {
				if raw := objGet(part, "text"); !isNullish(raw) {
					text = jsString(raw)
				}
				break
			}
		}
	}
	value := result.Get("structuredContent")
	if value == jsjson.Undefined {
		parsed, err := jsjson.Parse(text)
		if err == nil {
			value = parsed
		} else {
			value = jsjson.New("text", text)
		}
	}
	if err := checkMekoError(name, value, truthy(result.Get("isError")), text, c.key); err != nil {
		return nil, err
	}
	return value, nil
}

func (c *Client) conversationID(beforeCreate func() error) (string, error) {
	if c.conversation == "" {
		args := jsjson.New("session_id", "proofmemory-gate", "title", "ProofMemory gate")
		created, err := c.call("conversation_create", args, beforeCreate)
		if err != nil {
			return "", err
		}
		rawID := objGet(created, "id")
		if isNullish(rawID) {
			rawID = objGet(created, "conversation_id")
		}
		if isNullish(rawID) {
			rawID = ""
		}
		c.conversation = jsString(rawID)
		if c.conversation == "" {
			return "", &MekoUnavailable{Message: "conversation_create returned no id"}
		}
	}
	return c.conversation, nil
}

// CheckTools compares what this client sends with what the server says it accepts today.
func (c *Client) CheckTools() ([]string, error) {
	if err := c.connect(); err != nil {
		return nil, err
	}
	var tools []any
	cursor := ""
	for {
		params := jsjson.New()
		if cursor != "" {
			params.Set("cursor", cursor)
		}
		page, err := c.request("tools/list", params)
		if err != nil {
			return nil, err
		}
		list, ok := page.Get("tools").([]any)
		if !ok {
			return nil, &MekoUnavailable{Message: unreadableReply}
		}
		tools = append(tools, list...)
		next := page.Get("nextCursor")
		if !truthy(next) {
			break
		}
		cursor = jsString(next)
	}
	problems := []string{}
	for _, entry := range needed {
		var properties *jsjson.Object
		for _, tool := range tools {
			if objGet(tool, "name") == entry.name {
				if p, ok := objGet(objGet(tool, "inputSchema"), "properties").(*jsjson.Object); ok {
					properties = p
				}
				break
			}
		}
		var missing []string
		if properties != nil {
			for _, arg := range entry.args {
				if properties.Get(arg) == jsjson.Undefined {
					missing = append(missing, arg)
				}
			}
		} else {
			missing = []string{"the tool itself"}
		}
		if len(missing) > 0 {
			problems = append(problems, fmt.Sprintf("%s is missing %s", entry.name, strings.Join(missing, ", ")))
		}
	}
	return problems, nil
}

func (c *Client) FindMemory(text, receiptID, receiptHash string, promoted bool, beforeCreate func() error) (*jsjson.Object, error) {
	conversation, err := c.conversationID(beforeCreate)
	if err != nil {
		return nil, err
	}
	page := float64(1)
	pages := float64(1)
	for page <= pages {
		args := jsjson.New("conversation_id", conversation, "promoted", promoted, "page", page, "page_size", float64(100))
		list, err := c.call("memory_get_all", args, nil)
		if err != nil {
			return nil, err
		}
		key := "memories"
		if promoted {
			key = "promoted_memories"
		}
		rows, ok := objGet(list, key).([]any)
		if !ok {
			return nil, &MekoUnavailable{Message: "memory_get_all returned no list of memories"}
		}
		for _, row := range rows {
			if obj, ok := row.(*jsjson.Object); ok && matchesMemory(obj, text, receiptID, receiptHash) {
				return obj, nil
			}
		}
		totalPages := objGet(list, "total_pages")
		if isNullish(totalPages) {
			pages = 1
		} else {
			pages = jsNumber(totalPages)
			if math.IsNaN(pages) || math.IsInf(pages, 0) {
				return nil, &MekoUnavailable{Message: "memory_get_all returned an invalid page count"}
			}
		}
		page++
	}
	return nil, nil
}

func (c *Client) AddMemory(text string, metadata *jsjson.Object) error {
	conversation, err := c.conversationID(nil)
	if err != nil {
		return err
	}
	args := jsjson.New("text", text, "conversation_id", conversation, "metadata", jsjson.Stringify(metadata, 0))
	_, err = c.call("memory_add", args, nil)
	return err
}

func (c *Client) Promote(memoryID string) error {
	conversation, err := c.conversationID(nil)
	if err != nil {
		return err
	}
	args := jsjson.New("conversation_id", conversation, "memory_ids", []any{memoryID})
	_, err = c.call("memory_promote", args, nil)
	return err
}

func (c *Client) PutArtifact(filename, content string) error {
	conversation, err := c.conversationID(nil)
	if err != nil {
		return err
	}
	args := jsjson.New(
		"filename", filename,
		"content_base64", base64.StdEncoding.EncodeToString([]byte(jsjson.UTF8(content))),
		"content_type", "application/json",
		"conversation_id", conversation,
	)
	_, err = c.call("artifact_put", args, nil)
	return err
}

// AddTrace stores a reasoning trace. The seed makes a repeated call store the turn once.
func (c *Client) AddTrace(seed, input, output, reasoning string) error {
	conversation, err := c.conversationID(nil)
	if err != nil {
		return err
	}
	args := jsjson.New("conversation_id", conversation, "input", input, "output", output, "reasoning", reasoning, "seed", seed)
	_, err = c.call("conversation_add_message", args, nil)
	return err
}

// Upload errors may contain signed URLs, document names or messages supplied by
// the server. Report the failed stage and any HTTP status without that data.
func uploadError(stage string, err error) error {
	message := "Could not " + stage
	if unavailable, ok := err.(*MekoUnavailable); ok && unavailable.status != 0 {
		message += fmt.Sprintf(" (HTTP %d)", unavailable.status)
	}
	return &MekoUnavailable{Message: message + "."}
}

func (c *Client) UploadDocument(filename string, data []byte) (string, error) {
	conversation, err := c.conversationID(nil)
	if err != nil {
		return "", uploadError("start the Meko upload session", err)
	}
	sum := sha256.Sum256(data)
	head := data
	if len(head) > 3072 {
		head = head[:3072]
	}
	ticketArgs := jsjson.New(
		"filename", filename,
		"size", float64(len(data)),
		"content_hash", hex.EncodeToString(sum[:]),
		"content_head_base64", base64.StdEncoding.EncodeToString(head),
		"conversation_id", conversation,
	)
	ticket, err := c.call("knowledgebase_upload_document", ticketArgs, nil)
	if err != nil {
		return "", uploadError("request a Meko upload ticket", err)
	}
	if truthy(objGet(ticket, "already_uploaded")) {
		return "already uploaded", nil
	}
	fields, ok := objGet(ticket, "fields").(*jsjson.Object)
	if !ok || fields == nil {
		return "", &MekoUnavailable{Message: "knowledgebase_upload_document returned no upload fields"}
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, name := range fields.Keys(false) {
		if err := writer.WriteField(name, jsString(fields.Get(name))); err != nil {
			return "", uploadError("prepare the upload", err)
		}
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return "", uploadError("prepare the upload", err)
	}
	if _, err := part.Write(data); err != nil {
		return "", uploadError("prepare the upload", err)
	}
	if err := writer.Close(); err != nil {
		return "", uploadError("prepare the upload", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, jsString(objGet(ticket, "url")), &body)
	if err != nil {
		return "", uploadError("read the Meko upload URL", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", uploadError("send the document to Meko", err)
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", &MekoUnavailable{Message: fmt.Sprintf("Document upload failed with HTTP %d.", resp.StatusCode)}
	}
	key := objGet(ticket, "key")
	for range 30 {
		status, err := c.call("knowledgebase_document_status", jsjson.New("document_key", key, "conversation_id", conversation), nil)
		if err != nil {
			return "", uploadError("check Meko indexing status", err)
		}
		state := objGet(status, "state")
		if state == "completed" {
			return "indexed", nil
		}
		if state == "failed" || state == "abandoned" || state == "oversized" {
			return "", &MekoUnavailable{Message: fmt.Sprintf("Meko indexing ended with status %s.", state)}
		}
		time.Sleep(2 * time.Second)
	}
	return "uploaded, still indexing", nil
}

func (c *Client) Search(query string, limit int) (any, error) {
	conversation, err := c.conversationID(nil)
	if err != nil {
		return nil, err
	}
	return c.call("knowledgebase_search", jsjson.New("query", query, "conversation_id", conversation, "limit", float64(limit)), nil)
}
