// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
//
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
// Software Foundation, either version 3 of the License, or (at your option)
// any later version.

// This program is distributed in the hope that it will be useful, but WITHOUT
// ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or
// FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for
// more details.

// You should have received a copy of the GNU General Public License along with
// this program. If not, see <https://www.gnu.org/licenses/gpl-3.0.html>.
package remote

import (
	"reflect"
	"sync"

	"github.com/godbus/dbus/v5"
)

// callOrder runs each client's calls one at a time, in the order they
// arrived. D-Bus keeps that order, and clients rely on it: they send an
// interruption and then a message without waiting for the first reply. But
// godbus starts a goroutine for every call, so the interruption could run
// last and silence the message. Different clients do not wait for each other.
type callOrder struct {
	mutex  sync.Mutex
	queues map[string][]*orderedCall // by sender, oldest first
}

type callID struct {
	sender string
	serial uint32
}

type orderedCall struct {
	serial   uint32
	turn     chan struct{} // closed when the call is first in its queue
	finished bool
}

func newCallOrder() *callOrder {
	return &callOrder{queues: map[string][]*orderedCall{}}
}

func (order *callOrder) findLocked(id callID) *orderedCall {
	for _, call := range order.queues[id.sender] {
		if call.serial == id.serial && !call.finished {
			return call
		}
	}
	return nil
}

func messageSender(message *dbus.Message) string {
	sender, _ := message.Headers[dbus.FieldSender].Value().(string)
	return sender
}

// arrived is the connection's incoming interceptor. The goroutine reading the
// bus runs it for one message at a time, before starting the call.
func (order *callOrder) arrived(message *dbus.Message) {
	if message.Type != dbus.TypeMethodCall {
		return
	}
	// godbus can answer Introspect itself. With no reply wanted, nothing
	// would then show that the call had ended.
	if member, _ := message.Headers[dbus.FieldMember].Value().(string); member == "Introspect" {
		return
	}
	sender := messageSender(message)
	call := &orderedCall{serial: message.Serial(), turn: make(chan struct{})}
	order.mutex.Lock()
	defer order.mutex.Unlock()
	if len(order.queues[sender]) == 0 {
		close(call.turn)
	}
	order.queues[sender] = append(order.queues[sender], call)
}

// answered is the outgoing interceptor. It ends calls which godbus refused
// or answered without running a method of ours.
func (order *callOrder) answered(message *dbus.Message) {
	if message.Type != dbus.TypeMethodReply && message.Type != dbus.TypeError {
		return
	}
	client, _ := message.Headers[dbus.FieldDestination].Value().(string)
	serial, _ := message.Headers[dbus.FieldReplySerial].Value().(uint32)
	order.finish(callID{client, serial})
}

func (order *callOrder) wait(id callID) {
	order.mutex.Lock()
	call := order.findLocked(id)
	order.mutex.Unlock()
	if call != nil {
		<-call.turn
	}
}

// finish can end a refused call before its turn. The calls behind it still
// wait for the ones ahead.
func (order *callOrder) finish(id callID) {
	order.mutex.Lock()
	defer order.mutex.Unlock()
	call := order.findLocked(id)
	if call == nil {
		return
	}
	call.finished = true
	queue := order.queues[id.sender]
	if queue[0] != call {
		return
	}
	for len(queue) > 0 && queue[0].finished {
		queue[0] = nil
		queue = queue[1:]
	}
	if len(queue) == 0 {
		delete(order.queues, id.sender)
		return
	}
	order.queues[id.sender] = queue
	close(queue[0].turn)
}

// methods returns object's D-Bus methods, each waiting for its turn. Methods
// which do not ask for the sender are returned unchanged.
func (order *callOrder) methods(object any) map[string]any {
	value := reflect.ValueOf(object)
	methods := make(map[string]any, value.NumMethod())
	for index := range value.NumMethod() {
		name, method := value.Type().Method(index).Name, value.Method(index)
		signature := method.Type()
		if signature.NumIn() == 0 || signature.In(0) != reflect.TypeFor[dbus.Sender]() {
			methods[name] = method.Interface()
			continue
		}
		// Ask godbus for the whole message, which identifies the call.
		in := []reflect.Type{reflect.TypeFor[dbus.Message]()}
		for argument := 1; argument < signature.NumIn(); argument++ {
			in = append(in, signature.In(argument))
		}
		out := make([]reflect.Type, signature.NumOut())
		for result := range out {
			out[result] = signature.Out(result)
		}
		methods[name] = reflect.MakeFunc(reflect.FuncOf(in, out, false), func(arguments []reflect.Value) []reflect.Value {
			message := arguments[0].Interface().(dbus.Message)
			id := callID{messageSender(&message), message.Serial()}
			order.wait(id)
			defer order.finish(id)
			arguments[0] = reflect.ValueOf(dbus.Sender(id.sender))
			return method.Call(arguments)
		}).Interface()
	}
	return methods
}
