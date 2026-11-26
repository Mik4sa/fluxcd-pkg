/*
Copyright 2026 The Flux authors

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

package events

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"

	eventv1 "github.com/fluxcd/pkg/apis/event/v1"
	"github.com/fluxcd/pkg/runtime/events/eventstest"
)

// newInputProvider returns an unstructured object that mimics a
// ResourceSetInputProvider with exported inputs in its status.
func newInputProvider(annotations map[string]string, inputs ...map[string]any) *unstructured.Unstructured {
	exported := make([]any, 0, len(inputs))
	for _, in := range inputs {
		exported = append(exported, in)
	}
	u := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "fluxcd.controlplane.io/v1",
		"kind":       "ResourceSetInputProvider",
		"metadata": map[string]any{
			"name":      "podinfo",
			"namespace": "flux-system",
		},
		"spec": map[string]any{
			"type": "OCIArtifactTag",
			"url":  "oci://ghcr.io/stefanprodan/podinfo",
		},
		"status": map[string]any{
			"exportedInputs": exported,
		},
	}}
	u.SetAnnotations(annotations)
	return u
}

func Test_addMetadataFromExpression(t *testing.T) {
	const metadataKey = eventv1.MetadataAnnotation

	for _, tt := range []struct {
		name        string
		object      runtime.Object
		related     runtime.Object
		apiVersion  string
		kind        string
		annotations map[string]string
		expected    map[string]string
		err         string
	}{
		{
			name:        "no metadata annotation",
			object:      newInputProvider(nil),
			annotations: map[string]string{"event.toolkit.fluxcd.io/deploymentID": "123"},
			expected:    map[string]string{"event.toolkit.fluxcd.io/deploymentID": "123"},
		},
		{
			name:        "nil annotations",
			object:      newInputProvider(nil),
			annotations: nil,
			expected:    nil,
		},
		{
			name: "single exported input",
			object: newInputProvider(nil, map[string]any{
				"id": "48955639", "tag": "6.5.0", "digest": "sha256:abc",
			}),
			annotations: map[string]string{
				metadataKey: `{"tag": obj.status.exportedInputs[0].tag, "digest": obj.status.exportedInputs[0].digest}`,
			},
			expected: map[string]string{
				"event.toolkit.fluxcd.io/tag":    "6.5.0",
				"event.toolkit.fluxcd.io/digest": "sha256:abc",
			},
		},
		{
			name: "multiple exported inputs with transformMapEntry",
			object: newInputProvider(nil,
				map[string]any{"tag": "6.5.0", "digest": "sha256:abc"},
				map[string]any{"tag": "6.6.0", "digest": "sha256:def"},
			),
			annotations: map[string]string{
				metadataKey: `obj.status.exportedInputs.transformMapEntry(i, input,
					{"tag" + string(i): input.tag, "digest" + string(i): input.digest})`,
			},
			expected: map[string]string{
				"event.toolkit.fluxcd.io/tag0":    "6.5.0",
				"event.toolkit.fluxcd.io/digest0": "sha256:abc",
				"event.toolkit.fluxcd.io/tag1":    "6.6.0",
				"event.toolkit.fluxcd.io/digest1": "sha256:def",
			},
		},
		{
			name: "multiple exported inputs with lists.range",
			object: newInputProvider(nil,
				map[string]any{"tag": "6.5.0"},
				map[string]any{"tag": "6.6.0"},
			),
			annotations: map[string]string{
				metadataKey: `lists.range(obj.status.exportedInputs.size()).transformMapEntry(i, n,
					{"tag" + string(n): obj.status.exportedInputs[n].tag})`,
			},
			expected: map[string]string{
				"event.toolkit.fluxcd.io/tag0": "6.5.0",
				"event.toolkit.fluxcd.io/tag1": "6.6.0",
			},
		},
		{
			name:   "no exported inputs with a default",
			object: newInputProvider(nil),
			annotations: map[string]string{
				metadataKey: `obj.status.exportedInputs.size() > 0 ?
					{"tag": obj.status.exportedInputs[0].tag} : {"tag": "none"}`,
			},
			expected: map[string]string{
				"event.toolkit.fluxcd.io/tag": "none",
			},
		},
		{
			name: "typed object with empty TypeMeta gets apiVersion and kind from the reference",
			object: &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{Name: "webapp", Namespace: "gitops-system"},
				Data:       map[string]string{"version": "1.2.3"},
			},
			apiVersion: "v1",
			kind:       "ConfigMap",
			annotations: map[string]string{
				metadataKey: `{"version": obj.data.version, "object": obj.apiVersion + "/" + obj.kind + "/" + obj.metadata.name}`,
			},
			expected: map[string]string{
				"event.toolkit.fluxcd.io/version": "1.2.3",
				"event.toolkit.fluxcd.io/object":  "v1/ConfigMap/webapp",
			},
		},
		{
			name:   "related object",
			object: newInputProvider(nil),
			related: &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{Name: "related", Namespace: "gitops-system"},
			},
			annotations: map[string]string{
				metadataKey: `{"related": rel.metadata.name}`,
			},
			expected: map[string]string{
				"event.toolkit.fluxcd.io/related": "related",
			},
		},
		{
			name:   "no related object is an empty object",
			object: newInputProvider(nil),
			annotations: map[string]string{
				metadataKey: `{"related": has(rel.metadata) ? rel.metadata.name : "none"}`,
			},
			expected: map[string]string{
				"event.toolkit.fluxcd.io/related": "none",
			},
		},
		{
			name:    "typed nil related object is an empty object",
			object:  newInputProvider(nil),
			related: (*corev1.ConfigMap)(nil),
			annotations: map[string]string{
				metadataKey: `{"related": has(rel.metadata) ? rel.metadata.name : "none"}`,
			},
			expected: map[string]string{
				"event.toolkit.fluxcd.io/related": "none",
			},
		},
		{
			name:   "existing keys are not overwritten",
			object: newInputProvider(nil, map[string]any{"tag": "6.5.0"}),
			annotations: map[string]string{
				"event.toolkit.fluxcd.io/tag": "static",
				metadataKey:                   `{"tag": obj.status.exportedInputs[0].tag, "other": "value"}`,
			},
			expected: map[string]string{
				"event.toolkit.fluxcd.io/tag":   "static",
				"event.toolkit.fluxcd.io/other": "value",
			},
		},
		{
			name:   "invalid expression",
			object: newInputProvider(nil),
			annotations: map[string]string{
				"event.toolkit.fluxcd.io/deploymentID": "123",
				metadataKey:                            `{"tag": `,
			},
			expected: map[string]string{
				"event.toolkit.fluxcd.io/deploymentID": "123",
			},
			err: "failed to parse the CEL expression",
		},
		{
			name:   "non-existent field",
			object: newInputProvider(nil),
			annotations: map[string]string{
				metadataKey: `{"tag": obj.spec.doesNotExist}`,
			},
			expected: map[string]string{},
			err:      "no such key: doesNotExist",
		},
		{
			name:   "non-string value",
			object: newInputProvider(nil),
			annotations: map[string]string{
				metadataKey: `{"size": obj.status.exportedInputs.size()}`,
			},
			expected: map[string]string{},
			err:      "as map[string]string",
		},
		{
			name:   "non-map result",
			object: newInputProvider(nil),
			annotations: map[string]string{
				metadataKey: `obj.metadata.name`,
			},
			expected: map[string]string{},
			err:      "as map[string]string",
		},
		{
			name:   "empty key",
			object: newInputProvider(nil),
			annotations: map[string]string{
				metadataKey: `{"": "value"}`,
			},
			expected: map[string]string{},
			err:      "empty metadata key",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := addMetadataFromExpression(context.Background(), tt.annotations,
				tt.object, tt.related, tt.apiVersion, tt.kind)
			if tt.err != "" {
				require.Error(t, err)
				require.ErrorContains(t, err, eventv1.MetadataAnnotation)
				require.ErrorContains(t, err, tt.err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tt.expected, tt.annotations)
		})
	}
}

func Test_addMetadataFromExpression_doesNotMutateObject(t *testing.T) {
	u := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "podinfo", "namespace": "flux-system"},
	}}
	annotations := map[string]string{
		eventv1.MetadataAnnotation: `{"kind": obj.kind}`,
	}

	err := addMetadataFromExpression(context.Background(), annotations, u, nil,
		"fluxcd.controlplane.io/v1", "ResourceSetInputProvider")
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"event.toolkit.fluxcd.io/kind": "ResourceSetInputProvider",
	}, annotations)
	require.NotContains(t, u.Object, "kind")
	require.NotContains(t, u.Object, "apiVersion")
}

func TestEventRecorder_AnnotatedEventf_MetadataExpression(t *testing.T) {
	for _, tt := range []struct {
		name             string
		annotations      map[string]string
		expectedMetadata map[string]string
	}{
		{
			name: "metadata from expression is merged with static and input metadata",
			annotations: map[string]string{
				"event.toolkit.fluxcd.io/deploymentID": "e076e315-5a48-41c3-81c8-8d8bdee7d74d",
				eventv1.MetadataAnnotation:             `{"version": obj.data.version, "name": obj.metadata.name}`,
			},
			expectedMetadata: map[string]string{
				"test":                                 "true",
				"event.toolkit.fluxcd.io/deploymentID": "e076e315-5a48-41c3-81c8-8d8bdee7d74d",
				"event.toolkit.fluxcd.io/version":      "1.2.3",
				"event.toolkit.fluxcd.io/name":         "webapp",
			},
		},
		{
			name: "event is still sent when the expression fails",
			annotations: map[string]string{
				"event.toolkit.fluxcd.io/deploymentID": "e076e315-5a48-41c3-81c8-8d8bdee7d74d",
				eventv1.MetadataAnnotation:             `{"version": obj.data.doesNotExist}`,
			},
			expectedMetadata: map[string]string{
				"test":                                 "true",
				"event.toolkit.fluxcd.io/deploymentID": "e076e315-5a48-41c3-81c8-8d8bdee7d74d",
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sink := eventstest.NewSink(t)

			eventRecorder, err := NewRecorder(ctrl.Log, sink.URL(), "test-controller", WithManager(env))
			require.NoError(t, err)

			obj := &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:        "webapp",
					Namespace:   "gitops-system",
					Annotations: tt.annotations,
				},
				Data: map[string]string{"version": "1.2.3"},
			}

			eventRecorder.AnnotatedEventf(obj, nil, map[string]string{"test": "true"},
				corev1.EventTypeNormal, "sync", testAction, "%s", "sync object")
			require.Eventually(t, func() bool { return len(sink.Events()) == 1 }, time.Second, 10*time.Millisecond)

			payload := sink.Events()[0]
			require.Equal(t, tt.expectedMetadata, payload.Metadata)
			require.NotContains(t, payload.Metadata, eventv1.MetadataAnnotation)

			// The annotations of the object must not be mutated.
			require.Contains(t, obj.GetAnnotations(), eventv1.MetadataAnnotation)
		})
	}
}
