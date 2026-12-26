package builtins_test

import (
	"context"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/records"
)

// What serves every call of a port is given when it is opened: a method takes no
// event sink, no callback, no channel and no writer, in an argument or in a field
// of one. What there is to read, it returns. A method that can fail says so in its
// last result.
func TestPortSignatures(t *testing.T) {
	ports := []reflect.Type{
		reflect.TypeFor[bundle.Source](),
		reflect.TypeFor[driver.Driver](),
		reflect.TypeFor[orchestrator.Orchestrator](),
		reflect.TypeFor[orchestrator.NetworkManager](),
		reflect.TypeFor[orchestrator.VolumeManager](),
		reflect.TypeFor[orchestrator.ServiceReader](),
		reflect.TypeFor[orchestrator.ImageRemover](),
		reflect.TypeFor[records.Backend](),
		reflect.TypeFor[installer.Deployer](),
	}
	for _, port := range ports {
		t.Run(port.String(), func(t *testing.T) {
			for _, problem := range findSignatureProblems(port) {
				t.Error(problem)
			}
		})
	}
}

// misshapenPort breaks each rule once.
type misshapenPort interface {
	Tell(events event.Sink) error
	Run(ctx context.Context, operation struct{ Lines []func(string) }) error
	Follow(ctx context.Context, lines <-chan string) error
	Remove(ctx context.Context, name string)
	Copy(ctx context.Context, output io.Writer) error
}

func TestFindSignatureProblems(t *testing.T) {
	expectedProblems := []string{
		"builtins_test.misshapenPort.Copy takes a io.Writer",
		"builtins_test.misshapenPort.Follow takes a <-chan string",
		"builtins_test.misshapenPort.Remove returns no error",
		"builtins_test.misshapenPort.Run takes a func(string)",
		"builtins_test.misshapenPort.Tell takes a event.Sink",
	}
	problems := findSignatureProblems(reflect.TypeFor[misshapenPort]())
	if !slices.Equal(problems, expectedProblems) {
		t.Errorf("expected %q, got %q", expectedProblems, problems)
	}
}

func findSignatureProblems(port reflect.Type) []string {
	var problems []string
	for i := range port.NumMethod() {
		method := port.Method(i)
		methodName := port.String() + "." + method.Name

		takesContext := false
		for j := range method.Type.NumIn() {
			argumentType := method.Type.In(j)
			if argumentType == reflect.TypeFor[context.Context]() {
				takesContext = true
				continue
			}
			for _, liveType := range findLiveTypes(argumentType, map[reflect.Type]bool{}) {
				problems = append(problems, methodName+" takes a "+liveType.String())
			}
		}

		resultCount := method.Type.NumOut()
		returnsError := resultCount > 0 && method.Type.Out(resultCount-1) == reflect.TypeFor[error]()
		if takesContext && !returnsError {
			problems = append(problems, methodName+" returns no error")
		}
	}
	return problems
}

// findLiveTypes returns the sinks, the writers, the callbacks and the channels that
// a type is, or holds. A type is looked at once: it may hold itself.
func findLiveTypes(searchedType reflect.Type, visitedTypes map[reflect.Type]bool) []reflect.Type {
	if visitedTypes[searchedType] {
		return nil
	}
	visitedTypes[searchedType] = true

	if searchedType.Implements(reflect.TypeFor[event.Sink]()) || searchedType.Implements(reflect.TypeFor[io.Writer]()) {
		return []reflect.Type{searchedType}
	}
	switch searchedType.Kind() {
	case reflect.Func, reflect.Chan:
		return []reflect.Type{searchedType}
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		return findLiveTypes(searchedType.Elem(), visitedTypes)
	case reflect.Struct:
		// The fields of another module's type, as time.Location, are not the port's
		// choice.
		packagePath := searchedType.PkgPath()
		if packagePath != "" && !strings.HasPrefix(packagePath, "github.com/sntns/nemo/") {
			return nil
		}
		var liveTypes []reflect.Type
		for i := range searchedType.NumField() {
			liveTypes = append(liveTypes, findLiveTypes(searchedType.Field(i).Type, visitedTypes)...)
		}
		return liveTypes
	}
	return nil
}
