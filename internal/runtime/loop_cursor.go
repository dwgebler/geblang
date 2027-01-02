package runtime

import "strings"

// LoopCursor is the payload of a native iterator that holds a resource until it is closed.
type LoopCursor interface {
	ReleaseCursor()
}

// LoopCursorOf returns the cursor behind a native iterator, or nil.
func LoopCursorOf(iterator *Instance) LoopCursor {
	object, ok := iterator.Field("handle").(NativeObject)
	if !ok {
		return nil
	}
	cursor, _ := object.Payload.(LoopCursor)
	return cursor
}

// loopOpeners are the calls whose result only their caller holds, by module, class and name.
var loopOpeners = map[string]bool{
	"io.open": true, "file.open": true, "file.File": true, "streams.open": true,
	"resources.open": true, "resources.ResourceRoot.open": true, "sockets.dial": true,
	"redis.connect": true, "redis.Client": true, "redis.Client.subscribe": true, "redis.Client.psubscribe": true,
}

// IsLoopOpener reports whether the qualified name is one of the stdlib's opening calls.
func IsLoopOpener(qualified string) bool { return loopOpeners[qualified] }

// OpensForLoop reports whether the imported name qualified is a call whose result only its caller holds; bundled tells whether a module is the bundled stdlib's.
func OpensForLoop(qualified string, bundled func(module string) bool) bool {
	if !loopOpeners[qualified] {
		return false
	}
	module, _, _ := strings.Cut(qualified, ".")
	return module == "io" || bundled(module)
}

// ReceiverOpensForLoop is OpensForLoop for member called on receiver, a module or an instance.
func ReceiverOpensForLoop(receiver Value, member string, bundled func(module string) bool) bool {
	switch receiver := receiver.(type) {
	case *Module:
		return OpensForLoop(receiver.Canonical+"."+member, bundled)
	case *Instance:
		if receiver.Class == nil {
			return false
		}
		module := receiver.Class.DefinitionModule
		if module == "" {
			module = receiver.Class.Module
		}
		return OpensForLoop(module+"."+receiver.Class.Name+"."+member, bundled)
	}
	return false
}

// OpenedHandles returns the native handles behind the result of a call that OpensForLoop.
func OpenedHandles(opened Value) []NativeObject {
	switch opened := opened.(type) {
	case NativeObject:
		return []NativeObject{opened}
	case *Instance:
		var handles []NativeObject
		for _, field := range []string{"stream", "handle", "conn"} {
			if value, ok := opened.GetField(field); ok {
				handles = append(handles, OpenedHandles(value)...)
			}
		}
		return handles
	}
	return nil
}

// OpenedSubscription returns opened when it is a subscription on a connection that stays open, which ends through its own close method.
func OpenedSubscription(opened Value) *Instance {
	if instance, ok := opened.(*Instance); ok && instance.Class != nil && instance.Class.Name == "Subscription" {
		return instance
	}
	return nil
}
