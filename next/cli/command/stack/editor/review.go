package editor

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/target"
)

// reviewLine is a line of the review of the stack.
type reviewLine struct {
	step  step
	label string
	value string
	// installation is the installation that has its own value, or empty if the value is
	// that of the stack.
	installation string
	// indent is how far the line is from the left.
	indent int
	// isIncomplete is true if the line needs an answer.
	isIncomplete bool
	// isError is true for a line that is only an error. It is never cut.
	isError bool
	// question is the question that the line opens, or nil.
	question *question
	// isSave is true for the line that saves the stack.
	isSave bool
}

// opening returns the line with the question that it opens.
func (l reviewLine) opening(kind questionKind, name string) reviewLine {
	l.question = &question{kind: kind, name: name}
	return l
}

// listReviewLines returns the whole stack, with what the editor cannot change.
func (d *draft) listReviewLines() []reviewLine {
	if d.reviewLines == nil {
		d.reviewLines = d.buildReviewLines()
	}
	return d.reviewLines
}

func (d *draft) buildReviewLines() []reviewLine {
	var lines []reviewLine
	lines = append(lines, d.reviewName()...)
	lines = append(lines, d.reviewBundles()...)
	lines = append(lines, d.reviewTarget()...)
	lines = append(lines, d.reviewParameters()...)
	lines = append(lines, d.reviewCredentials()...)
	lines = append(lines, d.reviewKeptSettings()...)
	lines = append(lines, d.reviewErrors()...)
	return append(lines, d.reviewSave())
}

// listIncompleteSteps returns the steps that need an answer.
func (d *draft) listIncompleteSteps() map[step]bool {
	incompleteSteps := map[step]bool{}
	for _, line := range d.listReviewLines() {
		if line.isIncomplete {
			incompleteSteps[line.step] = true
		}
	}
	return incompleteSteps
}

func (d *draft) reviewName() []reviewLine {
	line := reviewLine{step: stepName, label: "Name", value: d.manifest.Name}
	if d.isNameGiven {
		return []reviewLine{line}
	}
	line.isIncomplete = manifest.ValidateStackName(d.manifest.Name) != nil
	return []reviewLine{line.opening(questionName, "")}
}

func (d *draft) reviewBundles() []reviewLine {
	remoteLine := reviewLine{step: stepBundles, label: "Bundles", value: d.manifest.Remote}
	if d.manifest.Remote == "" {
		remoteLine.value = "at the address of each one"
		if len(d.manifest.Installations) == 0 || len(d.listRemoteInstallations()) > 0 {
			remoteLine.value = "not given"
			remoteLine.isIncomplete = true
		}
	}
	lines := []reviewLine{remoteLine.opening(questionBundleSource, "")}

	for _, installation := range d.manifest.Installations {
		line := reviewLine{step: stepBundles, label: installation.Name, indent: 1}
		switch {
		case installation.External != nil:
			line.value = strings.TrimSpace("external " + installation.External.Repository)
		case installation.Bundle.File != "":
			line.value = installation.Bundle.File
		default:
			line.value = strings.TrimPrefix(installation.Bundle.Repository+" "+installation.Bundle.Version, " ")
			line = line.opening(questionVersion, installation.Name)
			if installation.Bundle.Version == "" {
				line.value += "no version"
				line.isIncomplete = true
			}
		}
		lines = append(lines, line)

		bundleRead := d.reader.bundles[d.getBundleAddress(installation)]
		if bundleRead.isReading {
			lines = append(lines, reviewLine{step: stepBundles, label: formatReading("the bundle"), indent: 2})
		}
		if bundleRead.err != nil {
			lines = append(lines, reviewLine{step: stepBundles, label: bundleRead.err.Error(), indent: 2, isIncomplete: true, isError: true})
		}
		lines = append(lines, d.reviewDependencies(installation)...)
		lines = append(lines, d.reviewKeptInstallationSettings(installation)...)
	}
	return lines
}

func (d *draft) reviewTarget() []reviewLine {
	manifestTarget := d.manifest.Target
	lines := []reviewLine{{step: stepTarget, label: "Target"}}

	orchestratorLine := reviewLine{step: stepTarget, label: "orchestrator", value: cmp.Or(manifestTarget.Orchestrator, "none"), indent: 1}
	if !d.isOrchestratorChosen {
		orchestratorLine.value = "not chosen"
		orchestratorLine.isIncomplete = true
	}
	lines = append(lines, orchestratorLine.opening(questionOrchestrator, ""))

	for _, question := range d.listQuestions() {
		line := reviewLine{step: stepTarget, label: string(question.kind), indent: 1}
		switch question.kind {
		case questionKubeconfig:
			line.value = newKubeconfigScreen(d).formatAnswer("the one of kubectl")
			if err := d.readKubernetesSetting(kubeconfigKey, &manifest.Source{}); err != nil {
				line.value = err.Error()
				line.isIncomplete = true
			}
		case questionKubeContext:
			line.value = cmp.Or(newKubeContextScreen(d).text(), "the current one")
			if err := d.readKubernetesSetting(kubeContextKey, new(string)); err != nil {
				line.value = err.Error()
				line.isIncomplete = true
			}
		case questionDocker:
			line.value = "the one of the docker command"
			if d.dockerSource == dockerAtHost {
				line.value = cmp.Or(manifestTarget.Host, "no address")
				line.isIncomplete = manifestTarget.Host == ""
			}
			if d.dockerSource == dockerInContext {
				line.value = "context " + cmp.Or(manifestTarget.Context, "without a name")
				line.isIncomplete = manifestTarget.Context == ""
			}
			if d.refusesDockerAddress() {
				line.value += ", which nemo up refuses for " + manifestTarget.Orchestrator
				line.isIncomplete = true
			}
		case questionImages:
			line.value = "pulled by the target"
			if manifestTarget.Images == target.ImagesLoad {
				line.value = "loaded by nemo"
				if !d.engine.IsDockerTarget(manifestTarget) {
					line.value += ", which this target does not support"
					line.isIncomplete = true
				}
			}
		case questionVolumeType:
			volumeType, isGiven := manifestTarget.Volumes[question.name]
			line.label = "volumes " + question.name
			line.value = formatVolumeType(volumeType)
			if !isGiven {
				line.value = "a bundle uses this type: say what it is"
				line.isIncomplete = true
			}
		default:
			continue
		}
		lines = append(lines, line.opening(question.kind, question.name))
	}
	return lines
}

func (d *draft) reviewParameters() []reviewLine {
	var lines []reviewLine
	for _, parameter := range d.listParameters() {
		line := reviewLine{step: stepParameters, label: parameter.name, indent: 1}
		value, isGiven := d.manifest.Parameters[parameter.name]
		isDeclared := len(parameter.declaredBy) > 0
		switch {
		case isGiven && !isDeclared && d.areBundlesRead():
			line.value = "no bundle declares it"
			line.isIncomplete = true
		case isGiven:
			line.value = formatParameterValue(value, parameter.isSecret || !isDeclared)
		case len(parameter.missingFor) > 0:
			line.value = "required by " + strings.Join(parameter.missingFor, ", ")
			line.isIncomplete = true
		case len(parameter.givenBy) == len(parameter.declaredBy):
			continue // reviewInstallationParameters has the value of each one
		case parameter.defaultValue != "":
			line.value = parameter.defaultValue + " (default)"
		default:
			line.value = "not given"
		}
		lines = append(lines, line.opening(questionParameter, parameter.name))
	}
	for _, installation := range d.manifest.Installations {
		lines = append(lines, d.reviewInstallationParameters(installation)...)
	}
	return addTitle(lines, "Parameters")
}

func (d *draft) reviewCredentials() []reviewLine {
	var lines []reviewLine
	for _, credential := range d.listCredentials() {
		line := reviewLine{step: stepCredentials, label: credential.name, indent: 1}
		givenCredential, isGiven := findCredential(d.manifest.Credentials, credential.name)
		switch {
		case isGiven && len(credential.declaredBy) == 0 && d.areBundlesRead():
			line.value = "no bundle declares it"
			line.isIncomplete = true
		case isGiven:
			line.value = formatSource(givenCredential.Source)
		case len(credential.missingFor) > 0:
			line.value = "required by " + strings.Join(credential.missingFor, ", ")
			line.isIncomplete = true
		case len(credential.givenBy) == len(credential.declaredBy):
			continue // reviewInstallationCredentials has the value of each one
		default:
			line.value = "not given"
		}
		lines = append(lines, line.opening(questionCredential, credential.name))
	}
	for _, installation := range d.manifest.Installations {
		lines = append(lines, d.reviewInstallationCredentials(installation)...)
	}
	return addTitle(lines, "Credentials")
}

// addTitle returns the lines of the inputs under their title, by name. The value of the
// stack comes before those of the installations.
func addTitle(lines []reviewLine, title string) []reviewLine {
	if len(lines) == 0 {
		return nil
	}
	slices.SortStableFunc(lines, func(a, b reviewLine) int { return strings.Compare(a.label, b.label) })
	return append([]reviewLine{{step: lines[0].step, label: title}}, lines...)
}

// reviewErrors returns why the manifest cannot be saved.
func (d *draft) reviewErrors() []reviewLine {
	err := d.manifest.Validate()
	if err == nil {
		return nil
	}
	lines := []reviewLine{{step: stepReview, label: "Errors of the manifest"}}
	for _, diagnostic := range errdefs.AsDiagnostics(err) {
		lines = append(lines, reviewLine{step: stepReview, label: diagnostic.Error(), indent: 1, isIncomplete: true, isError: true})
	}
	return lines
}

func (d *draft) reviewSave() reviewLine {
	verb := "Save"
	switch d.mode {
	case ModeCreate:
		verb = "Create"
	case ModeImport:
		verb = "Import"
	}
	return reviewLine{step: stepReview, label: fmt.Sprintf("%s stack %s", verb, d.manifest.Name), isSave: true}
}
