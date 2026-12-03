package main

/*
#include <stdint.h>
#include <stdlib.h>

typedef struct {
	void* ptr;
	size_t len;
} cliproxy_buffer;

typedef int (*cliproxy_host_call_fn)(void*, const char*, const uint8_t*, size_t, cliproxy_buffer*);
typedef void (*cliproxy_host_free_fn)(void*, size_t);

typedef struct {
	uint32_t abi_version;
	void* host_ctx;
	cliproxy_host_call_fn call;
	cliproxy_host_free_fn free_buffer;
} cliproxy_host_api;

typedef int (*cliproxy_plugin_call_fn)(char*, uint8_t*, size_t, cliproxy_buffer*);
typedef void (*cliproxy_plugin_free_fn)(void*, size_t);
typedef void (*cliproxy_plugin_shutdown_fn)(void);

typedef struct {
	uint32_t abi_version;
	cliproxy_plugin_call_fn call;
	cliproxy_plugin_free_fn free_buffer;
	cliproxy_plugin_shutdown_fn shutdown;
} cliproxy_plugin_api;

extern int cliproxyPluginCall(char*, uint8_t*, size_t, cliproxy_buffer*);
extern void cliproxyPluginFree(void*, size_t);
extern void cliproxyPluginShutdown(void);

*/
import "C"

import (
	"encoding/json"
	"unsafe"
)

func main() {}

//export cliproxy_plugin_init
func cliproxy_plugin_init(host *C.cliproxy_host_api, p *C.cliproxy_plugin_api) C.int {
	if host == nil || p == nil || host.abi_version != 1 {
		return 1
	}
	p.abi_version = 1
	p.call = C.cliproxy_plugin_call_fn(C.cliproxyPluginCall)
	p.free_buffer = C.cliproxy_plugin_free_fn(C.cliproxyPluginFree)
	p.shutdown = C.cliproxy_plugin_shutdown_fn(C.cliproxyPluginShutdown)
	return 0
}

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
