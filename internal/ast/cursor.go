package ast

// CursorCall returns the query call that opens the cursor a loop walks when the loop's source is that call, with or without .as(Class) after it; otherwise nil.
func CursorCall(iterable Expression) *CallExpression {
	for {
		call, ok := iterable.(*CallExpression)
		if !ok {
			return nil
		}
		selector, ok := call.Callee.(*SelectorExpression)
		if !ok || selector.Name == nil {
			return nil
		}
		switch selector.Name.Value {
		case "query", "queryWithTimeout":
			return call
		case "as":
			iterable = selector.Object
		default:
			return nil
		}
	}
}

// LoopOpening is a call in a loop's source that may open a file, connection or subscription for that loop alone.
type LoopOpening struct {
	Call *CallExpression
	// Qualified is the imported name the call is known to make, or "" when its receiver decides at run time.
	Qualified string
}

// LoopReader is the native reader that takes the handle it reads as its first argument.
const LoopReader = "io.readLines"

// LoopOpenings lists the calls in a loop's source that may open something nothing else can hold, outermost first; imported names the import a call's callee stands for, or "".
func LoopOpenings(source Expression, imported func(*CallExpression) string) []LoopOpening {
	var openings []LoopOpening
	for {
		call, ok := source.(*CallExpression)
		if !ok {
			return openings
		}
		if qualified := imported(call); qualified != "" {
			if qualified != LoopReader {
				return append(openings, LoopOpening{Call: call, Qualified: qualified})
			}
			if len(call.Arguments) == 0 || call.Arguments[0].Spread {
				return openings
			}
			source = call.Arguments[0].Value
			continue
		}
		selector, ok := call.Callee.(*SelectorExpression)
		if !ok || selector.Name == nil || selector.Parenthesized {
			return openings
		}
		switch selector.Name.Value {
		case "lines", "readLines":
			source = selector.Object
		case "subscribe", "psubscribe":
			openings = append(openings, LoopOpening{Call: call})
			source = selector.Object
		case "open", "File", "dial", "connect", "Client":
			return append(openings, LoopOpening{Call: call})
		default:
			return openings
		}
	}
}
