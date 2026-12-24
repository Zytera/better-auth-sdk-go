package listresp

import (
	"reflect"
	"strings"
	"testing"
)

type item struct {
	ID string `json:"id"`
}

func TestDecode(t *testing.T) {
	one := []item{{ID: "a"}}
	for body, want := range map[string]Page[item]{
		`[]`:                     {Items: []item{}},
		` [{"id":"a"}] `:         {Items: one, Total: 1},
		`{"items":[{"id":"a"}]}`: {Items: one, Total: 1}, // no total: what was received
		`{"items":[{"id":"a"}],"total":9,"limit":1,"offset":4}`: {Items: one, Total: 9, Limit: 1, Offset: 4},
		`{"items":[],"total":9,"limit":5,"offset":10}`:          {Items: []item{}, Total: 9, Limit: 5, Offset: 10},
	} {
		got, err := decode[item]([]byte(body), "items")
		if err != nil {
			t.Errorf("%s: %v", body, err)
			continue
		}
		if !reflect.DeepEqual(*got, want) {
			t.Errorf("%s: want %+v, got %+v", body, want, *got)
		}
	}
}

func TestDecode_Errors(t *testing.T) {
	for body, want := range map[string]string{
		``:                         "an empty body",
		`null`:                     "null",
		`true`:                     "a scalar",
		`{"users":[]}`:             "an object without it",
		`{"items":{"id":"a"}}`:     "an object without it",
		`["a"]`:                    "cannot unmarshal",
		`{"items":[],"total":"x"}`: `"total"`,
	} {
		got, err := decode[item]([]byte(body), "items")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want an error with %q, got %+v %v", body, want, got, err)
		}
	}
}
