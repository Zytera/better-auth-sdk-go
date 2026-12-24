// Package listresp decodes the list responses of Better Auth plugins.
//
// The server is not consistent about them: some endpoints answer with a bare JSON
// array and others with an object that wraps it ({"items": […], "total": …}). Any
// other shape is an error: silently reading it as an empty list makes "I could not
// understand the server" look like "there is nothing".
package listresp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	betterauth "github.com/Zytera/better-auth-sdk-go"
)

// Page is a decoded list response.
type Page[T any] struct {
	Items []T
	// Total is the server's count, or len(Items) when it sent none.
	Total int
	// Limit and Offset are the values the server says it applied, 0 when it sent none.
	Limit  int
	Offset int
}

// Get requests path and decodes its list, sent either as a bare array or as an object
// holding the array under key.
func Get[T any](ctx context.Context, r betterauth.Requester, path, key string) (*Page[T], error) {
	var raw json.RawMessage
	if err := r.Do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	page, err := decode[T](raw, key)
	if err != nil {
		// The query is left out: it carries user ids and invitation emails.
		route, _, _ := strings.Cut(path, "?")
		return nil, betterauth.WrapError(betterauth.ErrorTypeInternal, "unexpected list response from "+route, err)
	}
	return page, nil
}

func decode[T any](raw json.RawMessage, key string) (*Page[T], error) {
	raw = bytes.TrimSpace(raw)
	page := &Page[T]{}
	var total *int

	list := raw
	if bytes.HasPrefix(raw, []byte("{")) {
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return nil, err
		}
		list = bytes.TrimSpace(envelope[key])
		for name, dst := range map[string]interface{}{"total": &total, "limit": &page.Limit, "offset": &page.Offset} {
			if v, ok := envelope[name]; ok {
				if err := json.Unmarshal(v, dst); err != nil {
					return nil, fmt.Errorf("%q: %w", name, err)
				}
			}
		}
	}
	if !bytes.HasPrefix(list, []byte("[")) {
		return nil, fmt.Errorf("want a JSON array or an object with a %q array, got %s", key, describe(raw))
	}
	if err := json.Unmarshal(list, &page.Items); err != nil {
		return nil, err
	}

	page.Total = len(page.Items)
	if total != nil {
		page.Total = *total
	}
	return page, nil
}

// describe names the kind of JSON received, never its contents.
func describe(raw []byte) string {
	switch {
	case len(raw) == 0:
		return "an empty body"
	case raw[0] == '{':
		return "an object without it"
	case string(raw) == "null":
		return "null"
	default:
		return "a scalar"
	}
}
