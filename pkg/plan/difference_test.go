package plan

import (
	"reflect"
	"testing"
)

func TestDescribeDifference(t *testing.T) {
	createdNetwork := Node{
		ID:     "network:shop_default",
		Kind:   KindNetwork,
		Name:   "shop_default",
		Action: ActionCreate,
		Object: &Object{Hash: "sha256:a"},
	}
	recreatedNetwork := Node{
		ID:     "network:shop_default",
		Kind:   KindNetwork,
		Name:   "shop_default",
		Action: ActionRecreate,
		Object: &Object{Hash: "sha256:b"},
	}
	uninstalledLegacy := Node{ID: "installation:legacy", Kind: KindInstallation, Name: "legacy", Action: ActionUninstall}
	tests := map[string]struct {
		reviewedPlan       Plan
		newerPlan          Plan
		expectedDifference string
	}{
		"same node for another cause": {
			reviewedPlan: Plan{Nodes: []Node{{ID: "installation:api", Kind: KindInstallation, Name: "api", Action: ActionUpgrade, Causes: []Cause{{Code: CauseConverge}}, DependsOn: []string{}}}},
			newerPlan:    Plan{Nodes: []Node{{ID: "installation:api", Kind: KindInstallation, Name: "api", Action: ActionUpgrade, Causes: []Cause{{Code: CauseLastRunFailed}}}}},
		},
		"another action": {
			reviewedPlan:       Plan{Nodes: []Node{createdNetwork}},
			newerPlan:          Plan{Nodes: []Node{recreatedNetwork}},
			expectedDifference: "the action on network shop_default was create and is now recreate",
		},
		"one node less": {
			reviewedPlan:       Plan{Nodes: []Node{uninstalledLegacy}},
			expectedDifference: "the action on legacy was uninstall and is now nothing",
		},
		"one node more": {
			newerPlan:          Plan{Nodes: []Node{uninstalledLegacy}},
			expectedDifference: "the action on legacy was nothing and is now uninstall",
		},
		"another parameter": {
			reviewedPlan:       Plan{Nodes: []Node{{ID: "installation:api", Kind: KindInstallation, Name: "api", Action: ActionUpgrade, ParametersDigest: "sha256:a"}}},
			newerPlan:          Plan{Nodes: []Node{{ID: "installation:api", Kind: KindInstallation, Name: "api", Action: ActionUpgrade, ParametersDigest: "sha256:b"}}},
			expectedDifference: "the parameters of api changed",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			difference := test.reviewedPlan.DescribeDifference(&test.newerPlan)
			if difference != test.expectedDifference {
				t.Errorf("expected %q, got %q", test.expectedDifference, difference)
			}
		})
	}
}

// Every field of a node is compared, but its causes. A field that is added to Node is
// compared too.
func TestDescribeDifferenceComparesEveryField(t *testing.T) {
	checkFields(t, "", func(node *Node) reflect.Value {
		return reflect.ValueOf(node).Elem()
	})
}

// checkFields changes one field of a node at a time, the fields of its structs
// included, and checks that the difference is described. selectField returns the field
// of a node to change.
func checkFields(t *testing.T, fieldName string, selectField func(node *Node) reflect.Value) {
	t.Helper()
	reviewedNode := Node{Bundle: &BundleRef{}, Object: &Object{}}
	newerNode := Node{Bundle: &BundleRef{}, Object: &Object{}}
	field := selectField(&newerNode)
	switch field.Kind() {
	case reflect.Pointer:
		if field.IsNil() {
			field.Set(reflect.New(field.Type().Elem()))
			break
		}
		checkFields(t, fieldName, func(node *Node) reflect.Value {
			return selectField(node).Elem()
		})
		return
	case reflect.Struct:
		for i := range field.NumField() {
			structField := field.Type().Field(i)
			isNodeID := fieldName == "" && structField.Name == "ID" // the two plans are compared by it
			isInNoPlan := structField.Tag.Get("json") == "-"
			if isNodeID || isInNoPlan {
				continue
			}
			checkFields(t, fieldName+"."+structField.Name, func(node *Node) reflect.Value {
				return selectField(node).Field(i)
			})
		}
		return
	case reflect.String:
		field.SetString("changed")
	case reflect.Bool:
		field.SetBool(true)
	case reflect.Slice:
		field.Set(reflect.MakeSlice(field.Type(), 1, 1))
	case reflect.Map:
		field.Set(reflect.MakeMap(field.Type()))
		field.SetMapIndex(reflect.ValueOf("changed"), reflect.ValueOf("changed"))
	default:
		t.Fatalf("field %s has the unknown kind %s: add to this test how to change it", fieldName, field.Kind())
	}

	reviewedPlan := &Plan{Nodes: []Node{reviewedNode}}
	newerPlan := &Plan{Nodes: []Node{newerNode}}
	difference := reviewedPlan.DescribeDifference(newerPlan)
	isIgnored := fieldName == ".Causes"
	if (difference == "") != isIgnored {
		t.Errorf("field %s: expected its difference to be ignored or described, got %q", fieldName, difference)
	}
}
