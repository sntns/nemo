package editor

import "github.com/sntns/nemo/next/pkg/target"

// step is a group of questions, with its name at the top of the terminal.
type step string

const (
	stepName        step = "Name"
	stepBundles     step = "Bundles"
	stepTarget      step = "Target"
	stepParameters  step = "Parameters"
	stepCredentials step = "Credentials"
	stepReview      step = "Review"
)

// questionKind is a question. newScreen gives its screen.
type questionKind string

const (
	questionName         questionKind = "name"
	questionBundleSource questionKind = "bundle source"
	questionRegistry     questionKind = "registry"
	questionFolder       questionKind = "folder"
	questionRemote       questionKind = "remote"
	questionBundleNames  questionKind = "bundle names"
	questionLayouts      questionKind = "layouts"
	// questionVersion is for all the bundles, or for the installation that it names.
	questionVersion      questionKind = "version"
	questionOrchestrator questionKind = "orchestrator"
	questionKubeconfig   questionKind = "kubeconfig"
	questionKubeContext  questionKind = "context of the kubeconfig"
	questionDocker       questionKind = "docker"
	questionHost         questionKind = "host"
	questionContext      questionKind = "docker context"
	questionImages       questionKind = "images"
	questionVolumeType   questionKind = "volume type"
	questionParameter    questionKind = "parameter"
	questionCredential   questionKind = "credential"
	questionReview       questionKind = "review"
)

// question is a question about one thing: name is that of the installation, of the volume
// type, of the parameter or of the credential, and is empty for the other kinds.
type question struct {
	kind questionKind
	name string
	// installation is the installation that has its own value of the parameter or of the
	// credential. It is empty for the value of the stack.
	installation string
}

func (q question) step() step {
	switch q.kind {
	case questionName:
		return stepName
	case questionBundleSource, questionRegistry, questionFolder, questionRemote, questionBundleNames, questionLayouts, questionVersion:
		return stepBundles
	case questionOrchestrator, questionKubeconfig, questionKubeContext, questionDocker, questionHost, questionContext, questionImages, questionVolumeType:
		return stepTarget
	case questionParameter:
		return stepParameters
	case questionCredential:
		return stepCredentials
	default:
		return stepReview
	}
}

// listQuestions returns the questions in their order. They depend on the answers: those on
// the parameters, for example, are the parameters that the bundles declare.
func (d *draft) listQuestions() []question {
	if d.questions == nil {
		d.questions = d.buildQuestions()
	}
	return d.questions
}

func (d *draft) buildQuestions() []question {
	var questions []question
	if !d.isNameGiven {
		questions = append(questions, question{kind: questionName})
	}

	questions = append(questions, question{kind: questionBundleSource})
	switch d.bundleSource {
	case bundlesInRegistry:
		questions = append(questions,
			question{kind: questionRegistry},
			question{kind: questionBundleNames},
		)
	case bundlesInFolder:
		questions = append(questions,
			question{kind: questionFolder},
			question{kind: questionLayouts},
		)
	case bundlesAtRemote:
		questions = append(questions,
			question{kind: questionRemote},
			question{kind: questionBundleNames},
		)
	}
	if d.bundleSource != bundlesInFolder && len(d.listRemoteInstallations()) > 0 {
		questions = append(questions, question{kind: questionVersion})
	}

	questions = append(questions, question{kind: questionOrchestrator})
	if d.manifest.Target.Orchestrator == kubernetesName {
		questions = append(questions,
			question{kind: questionKubeconfig},
			question{kind: questionKubeContext},
		)
	}
	if d.usesDocker() {
		questions = append(questions, question{kind: questionDocker})
		switch d.dockerSource {
		case dockerAtHost:
			questions = append(questions, question{kind: questionHost})
		case dockerInContext:
			questions = append(questions, question{kind: questionContext})
		}
	}
	if d.engine.IsDockerTarget(d.manifest.Target) || d.manifest.Target.Images != "" {
		questions = append(questions, question{kind: questionImages})
	}
	for _, volumeType := range d.listVolumeTypes() {
		questions = append(questions, question{kind: questionVolumeType, name: volumeType})
	}

	for _, parameter := range d.listParameters() {
		questions = append(questions, question{kind: questionParameter, name: parameter.name})
	}
	for _, credential := range d.listCredentials() {
		questions = append(questions, question{kind: questionCredential, name: credential.name})
	}
	return append(questions, question{kind: questionReview})
}

// usesDocker is true if the manifest can say which Docker the stack is deployed on, or which
// one runs its installers. It is also true if the manifest gives one that nemo up refuses,
// so that a person sees it.
func (d *draft) usesDocker() bool {
	return d.manifest.Target.Host != "" || d.manifest.Target.Context != "" ||
		d.engine.IsDockerTarget(d.manifest.Target) ||
		d.manifest.Installer.DriverName() == target.DriverDocker && !d.refusesDockerAddress()
}

// refusesDockerAddress is true for Kubernetes: the Docker of the docker command runs the
// installers, and nemo up refuses another one.
func (d *draft) refusesDockerAddress() bool {
	return d.manifest.Target.Orchestrator == kubernetesName
}
