/*
Copyright 2021 The Flux authors

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Package events provides a Recorder and additional helpers to record Kubernetes Events on an external HTTP endpoint.
//
// # Custom event metadata
//
// The Recorder adds to the event metadata all the annotations of the involved
// object that are prefixed with the Event API Group, i.e.
// `event.toolkit.fluxcd.io/` (see RFC-0008).
//
// In addition, the annotation `event.toolkit.fluxcd.io/metadata` can be set
// on the involved object with a CEL expression that computes custom metadata
// from the object itself. The involved object is available in the expression
// as the variable `obj` and the related object (if any) as the variable `rel`.
// The expression must return a map whose keys and values are strings. Each
// entry of the returned map is added to the event metadata as if it had been
// specified as an annotation prefixed with the Event API Group. Entries do not
// overwrite metadata keys that are already present. If the expression fails,
// the error is logged and the event is recorded without the computed metadata.
// For example:
//
//	metadata:
//	  annotations:
//	    event.toolkit.fluxcd.io/metadata: |
//	      obj.status.exportedInputs.transformMapEntry(i, input,
//	        {"tag" + string(i): input.tag, "digest" + string(i): input.digest})
//
// # Testing
//
// Controllers that embed the Recorder can test the events they emit using the
// helpers provided here, picking the one that matches the assertion:
//
//   - FakeRecorder records emitted events into a channel for field-level unit
//     assertions (Reason, Action, message, annotations) without any HTTP or
//     apiserver dependency. Use NewNopRecorder to discard events entirely.
//   - The eventstest package provides Sink, an in-process HTTP server that
//     captures the Flux event/v1 payloads the Recorder posts to its webhook
//     address. Point a real Recorder at Sink.URL() to assert on the payload
//     shape actually sent to notification-controller.
//   - testenv.WaitForEvents polls the apiserver for the core/v1 Events the
//     Recorder writes, asserting they survive the round-trip. This is the only
//     helper that catches an event silently rejected by admission (for example,
//     a note longer than the apiserver limit on the strict events path).
package events
