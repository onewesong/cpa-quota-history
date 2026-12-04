#include "abi.h"
#include <pthread.h>

typedef struct {
	char* method;
	uint8_t* input;
	size_t len;
	cliproxy_buffer* output;
	int status;
} plugin_request;

static void* run_plugin_call(void* context) {
	plugin_request* request = context;
	request->status = cliproxyPluginCall(request->method, request->input, request->len, request->output);
	return NULL;
}

// The host and the dylib each have a Go runtime. On Intel macOS, entering
// the dylib on a host Go thread can reuse its goroutine TLS slot.
static int call_plugin(char* method, uint8_t* input, size_t len, cliproxy_buffer* output) {
	if (output == NULL) {
		return 1;
	}
	*output = (cliproxy_buffer){0};
	plugin_request request = {method, input, len, output, 1};
	pthread_t thread;
	if (pthread_create(&thread, NULL, run_plugin_call, &request) != 0) {
		return 1;
	}
	if (pthread_join(thread, NULL) != 0) {
		abort();
	}
	return request.status;
}

static void free_plugin_buffer(void* buffer, size_t len) {
	free(buffer);
}

static void* run_plugin_shutdown(void* context) {
	cliproxyPluginShutdown();
	return NULL;
}

static void shutdown_plugin(void) {
	pthread_t thread;
	if (pthread_create(&thread, NULL, run_plugin_shutdown, NULL) == 0 &&
		pthread_join(thread, NULL) != 0) {
		abort();
	}
}

__attribute__((visibility("default")))
int cliproxy_plugin_init(cliproxy_host_api* host, cliproxy_plugin_api* plugin) {
	if (host == NULL || plugin == NULL || host->abi_version != 1) {
		return 1;
	}
	*plugin = (cliproxy_plugin_api){1, call_plugin, free_plugin_buffer, shutdown_plugin};
	return 0;
}
