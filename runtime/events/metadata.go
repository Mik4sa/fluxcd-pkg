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
	"errors"
	"fmt"
	"maps"
	"reflect"
	"time"

	"k8s.io/apimachinery/pkg/runtime"

	eventv1 "github.com/fluxcd/pkg/apis/event/v1"
	"github.com/fluxcd/pkg/runtime/cel"
)

const (
	// metadataExpressionObjectVar is the name of the CEL variable holding
	// the involved object.
	metadataExpressionObjectVar = "obj"
	// metadataExpressionRelatedVar is the name of the CEL variable holding
	// the related object, or an empty object if there is no related object.
	metadataExpressionRelatedVar = "rel"
	// metadataExpressionTimeout is the maximum duration of the evaluation
	// of the metadata CEL expression.
	metadataExpressionTimeout = time.Second
)

// evaluateMetadataExpression evaluates the CEL expression specified in the
// eventv1.MetadataAnnotation annotation against the given objects.
//
// The involved object is available in the expression as the variable `obj`
// and the related object as the variable `rel`. Both are converted to their
// unstructured representation, so all the fields of the objects (apiVersion,
// kind, metadata, spec, status, ...) can be accessed. When there is no related
// object, `rel` is an empty object.
//
// The expression must return a map whose keys and values are strings, e.g.
// map(string, string), or map(string, dyn) where all the values are strings.
func evaluateMetadataExpression(ctx context.Context, expr string,
	object, related runtime.Object, objectAPIVersion, objectKind string) (map[string]string, error) {

	e, err := cel.NewExpression(expr)
	if err != nil {
		return nil, err
	}

	obj, err := toUnstructuredMap(object)
	if err != nil {
		return nil, fmt.Errorf("failed to convert the involved object to unstructured: %w", err)
	}
	// Objects retrieved with a typed client usually have an empty TypeMeta,
	// so we fill apiVersion and kind from the object reference.
	if _, ok := obj["apiVersion"]; !ok && objectAPIVersion != "" {
		obj["apiVersion"] = objectAPIVersion
	}
	if _, ok := obj["kind"]; !ok && objectKind != "" {
		obj["kind"] = objectKind
	}

	rel := map[string]any{}
	if related != nil && !isNilObject(related) {
		rel, err = toUnstructuredMap(related)
		if err != nil {
			return nil, fmt.Errorf("failed to convert the related object to unstructured: %w", err)
		}
	}

	ctx, cancel := context.WithTimeout(ctx, metadataExpressionTimeout)
	defer cancel()

	result, err := e.EvaluateStringMap(ctx, map[string]any{
		metadataExpressionObjectVar:  obj,
		metadataExpressionRelatedVar: rel,
	})
	if err != nil {
		return nil, err
	}

	for k := range result {
		if k == "" {
			return nil, errors.New("the CEL expression returned an empty metadata key")
		}
	}

	return result, nil
}

// addMetadataFromExpression evaluates the CEL expression from the
// eventv1.MetadataAnnotation annotation (if present in annotations)
// and adds the resulting entries to annotations, prefixed with the
// Event API Group. The annotation holding the expression is always
// removed from annotations, so the expression itself is never sent
// as event metadata. Keys that are already present in annotations
// (e.g. static event annotations from the object, or annotations
// provided by the controller) are not overwritten.
func addMetadataFromExpression(ctx context.Context, annotations map[string]string,
	object, related runtime.Object, objectAPIVersion, objectKind string) error {

	expr, ok := annotations[eventv1.MetadataAnnotation]
	if !ok {
		return nil
	}
	delete(annotations, eventv1.MetadataAnnotation)

	metadata, err := evaluateMetadataExpression(ctx, expr, object, related, objectAPIVersion, objectKind)
	if err != nil {
		return fmt.Errorf("failed to compute event metadata from the '%s' annotation: %w",
			eventv1.MetadataAnnotation, err)
	}

	for k, v := range metadata {
		key := eventv1.Group + "/" + k
		if _, exists := annotations[key]; exists {
			continue
		}
		annotations[key] = v
	}

	return nil
}

// toUnstructuredMap converts the given object to its unstructured
// representation.
func toUnstructuredMap(object runtime.Object) (map[string]any, error) {
	if u, ok := object.(runtime.Unstructured); ok {
		// Shallow copy so that adding top-level fields
		// does not mutate the original object.
		content := maps.Clone(u.UnstructuredContent())
		if content == nil {
			content = map[string]any{}
		}
		return content, nil
	}
	return runtime.DefaultUnstructuredConverter.ToUnstructured(object)
}

// isNilObject returns true if the given object is a typed nil pointer
// wrapped in a non-nil interface.
func isNilObject(object runtime.Object) bool {
	v := reflect.ValueOf(object)
	return v.Kind() == reflect.Pointer && v.IsNil()
}
