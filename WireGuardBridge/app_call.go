package main

/*
#include <stdlib.h>
*/
import "C"

import "github.com/cacggghp/vk-turn-proxy/android/bridge"

// appCall is privet@ndrei's (ios/) one door to the code it shares with the
// Android app: servers, links, calls, the tunnel's start config. Blocking —
// prepareCalls goes to the network; call it off the main thread.
//
//export appCall
func appCall(method *C.char, argsJSON *C.char) *C.char {
	return C.CString(bridge.Call(C.GoString(method), C.GoString(argsJSON)))
}
