package san_e2e

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

//go:embed engine.js
var engineJS string

func ptr[T any](v T) *T { return &v }

// fatalError is an error that waiting cannot fix: a strict mode violation, an
// invalid selector, an action that does not fit the element.
type fatalError struct{ msg string }

func (e *fatalError) Error() string { return e.msg }

func fatalf(format string, args ...any) error { return &fatalError{fmt.Sprintf(format, args...)} }

func isFatal(err error) bool {
	var f *fatalError
	return errors.As(err, &f)
}

const fatalMarker = "san_e2e:fatal:"

var groupSeq atomic.Int64

// obj is a remote object in one object group; the group is released at the
// end of an attempt.
type obj = runtime.RemoteObjectID

// call runs one engine op on this (a remote object) and returns the result as
// a remote object, or decodes it into out when out is not nil.
func (p *Page) call(ctx context.Context, this obj, out any, op string, args ...any) (obj, error) {
	callArgs := []*runtime.CallArgument{{Value: mustJSON(op)}}
	for _, a := range args {
		if id, ok := a.(obj); ok {
			callArgs = append(callArgs, &runtime.CallArgument{ObjectID: id})
			continue
		}
		callArgs = append(callArgs, &runtime.CallArgument{Value: mustJSON(a)})
	}
	res, err := chromedp.Call(ctx, runtime.CallFunctionOn, runtime.CallFunctionOnParams{
		FunctionDeclaration: engineJS,
		ObjectID:            this,
		Arguments:           callArgs,
		ReturnByValue:       ptr(out != nil),
		AwaitPromise:        ptr(true),
		Silent:              ptr(true),
	})
	if err != nil {
		return "", err
	}
	return engineResult(op, res.Result, res.ExceptionDetails, out)
}

// engineResult turns the result of an engine op into a remote object, or
// decodes it into out when out is not nil.
func engineResult(op string, res *runtime.RemoteObject, exc *runtime.ExceptionDetails, out any) (obj, error) {
	if exc != nil {
		msg := exceptionText(exc)
		if i := strings.Index(msg, fatalMarker); i >= 0 {
			msg = msg[i+len(fatalMarker):]
			if j := strings.Index(msg, "\n"); j >= 0 {
				msg = msg[:j]
			}
			return "", &fatalError{msg}
		}
		return "", errors.New("javascript: " + msg)
	}
	if out != nil {
		if res == nil || len(res.Value) == 0 {
			return "", nil
		}
		if err := json.Unmarshal(res.Value, out); err != nil {
			return "", fmt.Errorf("decode %s result: %w", op, err)
		}
		return "", nil
	}
	if res == nil || res.ObjectID == "" {
		return "", errors.New("engine op " + op + " returned nothing")
	}
	return res.ObjectID, nil
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func exceptionText(d *runtime.ExceptionDetails) string {
	if d.Exception != nil && d.Exception.Description != "" {
		return d.Exception.Description
	}
	if d.Exception != nil && len(d.Exception.Value) > 0 {
		return d.Text + " " + string(d.Exception.Value)
	}
	return d.Text
}

// resolution is the result of resolving a locator once.
type resolution struct {
	obj  obj // {els, hidden, steps, includeHidden} in the page
	info resolveInfo
}

type resolveInfo struct {
	Count       int      `json:"count"`
	Matches     []string `json:"matches"`
	HiddenCount int      `json:"hiddenCount"`
	Hidden      []string `json:"hidden"`
}

// jsStep is a locator step as the engine reads it.
type jsStep struct {
	K string `json:"k"`
	A string `json:"a,omitempty"`
	M *match `json:"m,omitempty"`
	N int    `json:"n"`
}

// resolve finds the elements of l now, with all steps in one call to the page
// so that a re-render cannot fall between two steps. The caller releases
// group.
func (l Locator) resolve(ctx context.Context, group string) (*resolution, error) {
	steps := make([]jsStep, len(l.steps))
	for i, s := range l.steps {
		steps[i] = jsStep{K: s.kind, A: s.arg, M: s.m, N: s.n}
	}
	expr := "(" + engineJS + ").call(document, \"resolve\", " +
		string(mustJSON(steps)) + ", " + string(mustJSON(l.hidden)) + ")"
	res, err := chromedp.Call(ctx, runtime.Evaluate, runtime.EvaluateParams{
		Expression: expr, ObjectGroup: group, Silent: ptr(true),
	})
	if err != nil {
		return nil, err
	}
	fin, err := engineResult("resolve", res.Result, res.ExceptionDetails, nil)
	if err != nil {
		return nil, err
	}
	r := &resolution{obj: fin}
	if _, err := l.p.call(ctx, fin, &r.info, "info"); err != nil {
		return nil, err
	}
	return r, nil
}

func releaseGroup(ctx context.Context, group string) {
	_, _ = chromedp.Call(ctx, runtime.ReleaseObjectGroup, runtime.ReleaseObjectGroupParams{ObjectGroup: group})
}
