package inputs_test

import (
	"encoding/base64"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/source"
)

func TestResolveInputs(t *testing.T) {
	tests := []struct {
		name   string
		change func(f *fixture)
		action string
		// expectedInputs are the variables and the files, in upper case, that the
		// installer is given.
		expectedInputs             []string
		expectedMissingCredentials []string
		expectedUnknownParameters  []string
		expectedError              string
	}{
		{
			name:           "an install",
			action:         "install",
			expectedInputs: []string{"CERTIFICATE", "DB_URL", "LOG_LEVEL", "PASSWORD", "SIZE", "STATE", "TOKEN"},
		},
		{
			name:           "an uninstall",
			action:         "uninstall",
			expectedInputs: []string{"CERTIFICATE", "DB_URL", "LOG_LEVEL", "PASSWORD", "STATE", "TOKEN"},
		},
		{
			name:                       "a status",
			action:                     "io.cnab.status",
			expectedInputs:             []string{"CERTIFICATE", "DB_URL", "LOG_LEVEL", "PASSWORD", "STATE", "TOKEN"},
			expectedMissingCredentials: []string{"audit"},
		},
		{
			name: "a required parameter that nobody gives",
			change: func(f *fixture) {
				delete(f.api.Parameters, "size")
			},
			action:        "install",
			expectedError: "parameter size is required but was not provided",
		},
		{
			name: "a required credential that nobody gives",
			change: func(f *fixture) {
				f.api.Credentials = nil
			},
			action:                     "install",
			expectedInputs:             []string{"CERTIFICATE", "DB_URL", "LOG_LEVEL", "PASSWORD", "SIZE", "STATE"},
			expectedMissingCredentials: []string{"token"},
		},
		{
			name: "a credential that cannot be read",
			change: func(f *fixture) {
				f.resolver.Sources = source.Func(func(_, _ string) (string, error) {
					return "", errors.New("vault is sealed")
				})
			},
			action:        "install",
			expectedError: "credential token: vault is sealed",
		},
		{
			name: "an output that is not recorded",
			change: func(f *fixture) {
				f.stackRecords.Installations["database"].Outputs = nil
			},
			action:                    "install",
			expectedInputs:            []string{"CERTIFICATE", "LOG_LEVEL", "PASSWORD", "SIZE", "STATE", "TOKEN"},
			expectedUnknownParameters: []string{"db-url"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			if tc.change != nil {
				tc.change(f)
			}

			resolved, err := f.resolver.ResolveInputs(f.stackRecords, f.newInstallation(t, apiBundleJSON), tc.action)

			if tc.expectedError != "" {
				if !errors.Is(err, errdefs.ErrInvalid) || !strings.Contains(err.Error(), tc.expectedError) {
					t.Errorf("expected the error %q, got %v", tc.expectedError, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(resolved.MissingCredentials, tc.expectedMissingCredentials) {
				t.Errorf("expected the missing credentials %v, got %v", tc.expectedMissingCredentials, resolved.MissingCredentials)
			}
			if !slices.Equal(resolved.UnknownParameters, tc.expectedUnknownParameters) {
				t.Errorf("expected the unknown parameters %v, got %v", tc.expectedUnknownParameters, resolved.UnknownParameters)
			}

			environment, files := resolved.BuildEnvironmentAndFiles()
			givenInputs := slices.Collect(maps.Keys(environment))
			for path := range files {
				givenInputs = append(givenInputs, strings.ToUpper(strings.TrimPrefix(path, "/")))
			}
			slices.Sort(givenInputs)
			if !slices.Equal(givenInputs, tc.expectedInputs) {
				t.Errorf("expected the inputs %v, got %v", tc.expectedInputs, givenInputs)
			}
			expectedCertificate := base64.StdEncoding.EncodeToString([]byte("PEM"))
			if string(files["/certificate"]) != expectedCertificate {
				t.Errorf("expected the certificate in base64, %q, got %q", expectedCertificate, files["/certificate"])
			}
		})
	}
}

// The bundle or the manifest says that a parameter is secret, and an output always
// is. The records have a digest of a secret, and the event bus masks it.
func TestResolveInputsHidesSecrets(t *testing.T) {
	f := newFixture()
	f.api.Sensitive = []string{"log-level"}

	resolved, err := f.resolver.ResolveInputs(f.stackRecords, f.newInstallation(t, apiBundleJSON), "install")
	if err != nil {
		t.Fatal(err)
	}

	var plainParameters []string
	for parameterName, recordedParameter := range resolved.RecordedInputs.Parameters {
		if recordedParameter.Value != nil || recordedParameter.Digest == "" {
			plainParameters = append(plainParameters, parameterName)
		}
	}
	if !slices.Equal(plainParameters, []string{"size"}) {
		t.Errorf("expected the records to have the value of size alone, got %v", plainParameters)
	}
	recordedToken := resolved.RecordedInputs.Credentials["token"]
	if recordedToken.Value != nil || recordedToken.Digest == "" {
		t.Errorf("expected the records to have a digest of the token, got %+v", recordedToken)
	}

	var secretValues []string
	for _, secretValue := range resolved.ListSecretValues() {
		secretValues = append(secretValues, string(secretValue))
	}
	expectedSecretValues := []string{
		"info",
		"hunter2",
		"PEM",
		base64.StdEncoding.EncodeToString([]byte("PEM")),
		"its own state",
		"postgres://nemo:s3cret@db",
		"value of TOKEN",
	}
	for _, expectedSecretValue := range expectedSecretValues {
		if !slices.Contains(secretValues, expectedSecretValue) {
			t.Errorf("expected %q to be masked, got %q", expectedSecretValue, secretValues)
		}
	}
}

// The records keep what only the install takes, for the uninstall.
func TestResolveInputsOfUpgradeKeepsInstallInputs(t *testing.T) {
	bundleJSON := strings.NewReplacer(
		`"destination": {"env": "REGION"}`, `"destination": {"env": "REGION"}, "applyTo": ["install", "uninstall"]`,
		`"destination": {"env": "PASSWORD"}`, `"destination": {"env": "PASSWORD"}, "applyTo": ["install", "uninstall"]`,
		`"applyTo": ["io.cnab.status"], "required": true`, `"applyTo": ["install", "uninstall"]`,
	).Replace(apiBundleJSON)
	previousInputs := records.Inputs{
		Parameters: map[string]records.InputValue{
			"region":    records.NewPlainInput("north"),
			"password":  {Digest: "aa"},
			"log-level": records.NewPlainInput("debug"),
		},
		Credentials: map[string]records.InputValue{
			"audit": {Digest: "bb"},
		},
	}
	f := newFixture()
	f.stackRecords.Installations["api"].Inputs = previousInputs
	f.api.Parameters["region"] = manifest.NewLiteralValue("south")

	resolved, err := f.resolver.ResolveInputs(f.stackRecords, f.newInstallation(t, bundleJSON), "upgrade")
	if err != nil {
		t.Fatal(err)
	}

	recordedInputs := resolved.RecordedInputs
	if !recordedInputs.Parameters["region"].Equal(previousInputs.Parameters["region"]) {
		t.Errorf("expected the region of the install, got %+v", recordedInputs.Parameters["region"])
	}
	if recordedInputs.Parameters["password"] != previousInputs.Parameters["password"] {
		t.Errorf("expected the password of the install, got %+v", recordedInputs.Parameters["password"])
	}
	if recordedInputs.Credentials["audit"] != previousInputs.Credentials["audit"] {
		t.Errorf("expected the credential audit of the install, got %+v", recordedInputs.Credentials["audit"])
	}
	if *recordedInputs.Parameters["log-level"].Value != "info" {
		t.Errorf("expected the log level of the upgrade, got %+v", recordedInputs.Parameters["log-level"])
	}
	_, isRegionGiven := resolved.Parameters["region"]
	if isRegionGiven {
		t.Error("expected the upgrade not to be given the region, which it does not take")
	}
}

// A new installation keeps nothing of a former one of the same name.
func TestResolveInputsOfInstallForgetsPreviousInputs(t *testing.T) {
	bundleJSON := strings.Replace(apiBundleJSON, `"destination": {"env": "REGION"}`, `"destination": {"env": "REGION"}, "applyTo": ["upgrade", "uninstall"]`, 1)
	f := newFixture()
	f.stackRecords.Installations["api"].Inputs = records.Inputs{
		Parameters: map[string]records.InputValue{
			"region": records.NewPlainInput("north"),
		},
	}
	f.api.Parameters = newLiteralValues(map[string]string{"size": "1"})

	resolved, err := f.resolver.ResolveInputs(f.stackRecords, f.newInstallation(t, bundleJSON), "install")
	if err != nil {
		t.Fatal(err)
	}
	_, isRegionRecorded := resolved.RecordedInputs.Parameters["region"]
	if isRegionRecorded {
		t.Errorf("expected no region in the records, got %+v", resolved.RecordedInputs)
	}
}

// If the manifest gives the version of a secret, the records have the version, and no
// digest.
func TestResolveInputsWithVersions(t *testing.T) {
	f := newFixture()
	password := f.api.Parameters["password"]
	password.Version = "2"
	f.api.Parameters["password"] = password
	f.api.Credentials[0].Version = "7"

	resolved, err := f.resolver.ResolveInputs(f.stackRecords, f.newInstallation(t, apiBundleJSON), "upgrade")
	if err != nil {
		t.Fatal(err)
	}

	recordedPassword := resolved.RecordedInputs.Parameters["password"]
	if recordedPassword != (records.InputValue{Version: "2"}) {
		t.Errorf("expected the version 2 alone, got %+v", recordedPassword)
	}
	recordedToken := resolved.RecordedInputs.Credentials["token"]
	if recordedToken != (records.InputValue{Version: "7"}) {
		t.Errorf("expected the version 7 alone, got %+v", recordedToken)
	}
}

// The same secret has the same digest at the next run of an installation, and another
// one in another installation: the records do not show that two share a secret.
func TestResolveInputsDigests(t *testing.T) {
	f := newFixture()
	resolveRecordedInputs := func() records.Inputs {
		t.Helper()
		resolved, err := f.resolver.ResolveInputs(f.stackRecords, f.newInstallation(t, apiBundleJSON), "upgrade")
		if err != nil {
			t.Fatal(err)
		}
		return resolved.RecordedInputs
	}
	firstInputs := resolveRecordedInputs()

	unrelatedInputs := resolveRecordedInputs()
	if unrelatedInputs.Parameters["password"].Equal(firstInputs.Parameters["password"]) {
		t.Error("expected another digest of the password without the first one in the records")
	}
	if unrelatedInputs.Credentials["token"].Equal(firstInputs.Credentials["token"]) {
		t.Error("expected another digest of the token without the first one in the records")
	}

	f.stackRecords.Installations["api"].Inputs = firstInputs
	sameInputs := resolveRecordedInputs()
	if !sameInputs.Parameters["password"].Equal(firstInputs.Parameters["password"]) {
		t.Error("expected the same digest of the same password")
	}
	if !sameInputs.Credentials["token"].Equal(firstInputs.Credentials["token"]) {
		t.Error("expected the same digest of the same token")
	}

	f.api.Parameters["password"] = manifest.NewLiteralValue("hunter3")
	f.api.Credentials[0].Source.Value = "ANOTHER"
	changedInputs := resolveRecordedInputs()
	if changedInputs.Parameters["password"].Equal(firstInputs.Parameters["password"]) {
		t.Error("expected another digest of another password")
	}
	if changedInputs.Credentials["token"].Equal(firstInputs.Credentials["token"]) {
		t.Error("expected another digest of another token")
	}
}

// A number has the form that JSON has: 0755 is not 755, and 0x1F is not 31.
func TestResolveInputsNumbers(t *testing.T) {
	tests := []struct {
		text      string
		isInteger bool
		isNumber  bool
		// expectedReason is after "is not of type integer".
		expectedReason string
	}{
		{text: "755", isInteger: true, isNumber: true},
		{text: "-5", isInteger: true, isNumber: true},
		{text: "1.10", isNumber: true},
		{text: "1e3", isNumber: true},
		{text: "0.5", isNumber: true},
		{text: "0755", expectedReason: ": a number cannot have leading zeros"},
		{text: "-00.5", expectedReason: ": a number cannot have leading zeros"},
		{text: "+5"},
		{text: "0x1F"},
		{text: "0x1p-2"},
		{text: "1_000"},
		{text: ".5"},
		{text: "inf"},
		{text: "NaN"},
	}
	for _, tc := range tests {
		t.Run(tc.text, func(t *testing.T) {
			isAcceptedByType := map[string]bool{
				"integer": tc.isInteger,
				"number":  tc.isNumber,
			}
			for typeName, isAccepted := range isAcceptedByType {
				bundleJSON := strings.Replace(apiBundleJSON, `"text": {"type": "string"},`, `"text": {"type": "string"}, "size": {"type": "`+typeName+`"},`, 1)
				bundleJSON = strings.Replace(bundleJSON, `"size": {"definition": "text"`, `"size": {"definition": "size"`, 1)
				f := newFixture()
				f.api.Parameters["size"] = manifest.NewLiteralValue(tc.text)

				_, err := f.resolver.ResolveInputs(f.stackRecords, f.newInstallation(t, bundleJSON), "upgrade")

				if isAccepted && err != nil {
					t.Errorf("expected %s to be accepted for the type %s, got %v", tc.text, typeName, err)
				}
				expectedError := `"` + tc.text + `" is not of type ` + typeName + tc.expectedReason
				if !isAccepted && (err == nil || !strings.HasSuffix(err.Error(), expectedError)) {
					t.Errorf("expected %q at the end of the error, got %v", expectedError, err)
				}
			}
		})
	}
}
