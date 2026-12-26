package convert_test

import (
	"maps"
	"testing"

	"github.com/sntns/nemo/next/pkg/installer/swarm/convert"
)

func TestFormatServiceName(t *testing.T) {
	serviceName := convert.NewNamespace("shop").FormatServiceName("web")
	if serviceName != "shop_web" {
		t.Errorf("expected shop_web, got %s", serviceName)
	}
}

func TestAddNamespaceLabel(t *testing.T) {
	givenLabels := map[string]string{"io.nemo.stack": "shop"}

	namespaceLabels := convert.AddNamespaceLabel(convert.NewNamespace("shop"), givenLabels)

	expectedLabels := map[string]string{
		"io.nemo.stack":              "shop",
		"com.docker.stack.namespace": "shop",
	}
	if !maps.Equal(namespaceLabels, expectedLabels) {
		t.Errorf("expected %q, got %q", expectedLabels, namespaceLabels)
	}
	if len(givenLabels) != 1 {
		t.Errorf("the labels given are changed: %q", givenLabels)
	}
}
