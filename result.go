package mcptool

import (
	"encoding/base64"
	"encoding/json"

	"github.com/nlink-jp/mcp/server"
	"github.com/nlink-jp/mcptool/internal/jsonw"
)

// Block is one content block of a tool result.
type Block struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// Content is what a handler returns to answer with blocks as given rather
// than one JSON text block (design §2.5).
type Content struct{ blocks []Block }

// Text answers with one text block (a get_usage manual comes back this way).
func Text(s string) Content { return Content{[]Block{{Type: "text", Text: s}}} }

// Blocks answers with the blocks in order.
func Blocks(b ...Block) Content { return Content{append([]Block(nil), b...)} }

// Image answers with one image block of data, base64-encoded.
func Image(data []byte, mime string) Content {
	return Content{[]Block{{Type: "image", Data: base64.StdEncoding.EncodeToString(data), MimeType: mime}}}
}

// toResult turns what a handler returned into the protocol's result
// (design §2.4, §2.5).
func toResult(out any, err error) *server.Result {
	if err != nil {
		return errorResult(err)
	}
	if c, ok := out.(Content); ok {
		return blocksResult(c.blocks, false)
	}
	body, mErr := jsonw.Marshal(out)
	if mErr != nil {
		return errorResult(NewError(CodeInternal, "the result could not be encoded"))
	}
	return blocksResult([]Block{{Type: "text", Text: string(body)}}, false)
}

func errorResult(err error) *server.Result {
	e, ok := asError(err)
	if !ok {
		e = NewError(CodeInternal, errorText(err))
	}
	body, mErr := jsonw.Marshal(e)
	if mErr != nil {
		// Details that cannot be encoded: keep the code and the message.
		body, _ = jsonw.Marshal(&Error{Code: e.Code, Message: e.Message, Retryable: e.Retryable})
	}
	return blocksResult([]Block{{Type: "text", Text: string(body)}}, true)
}

func blocksResult(blocks []Block, isError bool) *server.Result {
	r := &server.Result{IsError: isError, Content: make([]json.RawMessage, 0, len(blocks))}
	for _, b := range blocks {
		raw, err := jsonw.Marshal(b)
		if err != nil {
			continue // a Block of strings always encodes
		}
		r.Content = append(r.Content, raw)
	}
	return r
}

// errorText is err.Error(), or a fixed sentence when the error is a typed nil
// whose Error method cannot run (a nil *Error, say).
func errorText(err error) (s string) {
	defer func() {
		if recover() != nil {
			s = "the tool returned a nil error"
		}
	}()
	return err.Error()
}
