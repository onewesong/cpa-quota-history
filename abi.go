package main

/*
#include "abi.h"
*/
import "C"

import (
	"encoding/json"
	"unsafe"
)

func main() {}

//export cliproxyPluginCall
func cliproxyPluginCall(method *C.char, input *C.uint8_t, n C.size_t, out *C.cliproxy_buffer) C.int {
	if out == nil || method == nil || n > 8<<20 {
		return 1
	}
	out.ptr = nil
	out.len = 0
	var raw []byte
	if input != nil && n > 0 {
		raw = C.GoBytes(unsafe.Pointer(input), C.int(n))
	}
	result, err := dispatch(C.GoString(method), raw)
	payload := map[string]any{"ok": true, "result": result}
	if err != nil {
		payload = map[string]any{"ok": false, "error": map[string]string{"code": "plugin_error", "message": err.Error()}}
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return 1
	}
	out.ptr = C.CBytes(b)
	out.len = C.size_t(len(b))
	return 0
}

//export cliproxyPluginFree
func cliproxyPluginFree(p unsafe.Pointer, n C.size_t) { C.free(p) }

//export cliproxyPluginShutdown
func cliproxyPluginShutdown() { halt() }
