package kratix

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/syntasso/kratix/api/v1alpha1"
	"github.com/syntasso/kratix/work-creator/lib/helpers"
	"k8s.io/apimachinery/pkg/runtime/schema"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8sjson "k8s.io/apimachinery/pkg/util/json"
	"k8s.io/client-go/util/retry"

	"sigs.k8s.io/yaml"
)

// The SDK interface implements the Kratix SDK core library function
type SDKInvoker interface {
	// ReadResourceInput reads the file in /kratix/input/object.yaml and returns a Resource
	ReadResourceInput() (Resource, error)
	// ReadPromiseInput reads the file in /kratix/input/object.yaml and returns a Resource
	ReadPromiseInput() (Promise, error)
	// ReadDestinationSelectors
	ReadDestinationSelectors() ([]DestinationSelector, error)
	// ReadStatus reads the /kratix/metadata/status.yaml
	ReadStatus() (Status, error)
	// WriteOutput writes the content to the specifies file at the path /kratix/output/filepath
	WriteOutput(filepath string, content []byte) error
	// WriteStatus writes the specified status to the /kratix/metadata/status.yaml
	WriteStatus(status Status) error
	// WriteDestinationSelectors writes the specified Destination Selectors to the /kratix/metadata/destination_selectors.yaml
	WriteDestinationSelectors(selectors []DestinationSelector) error
	// WorkflowAction returns the value of KRATIX_WORKFLOW_ACTION environment variable
	WorkflowAction() string
	// WorkflowType returns the value of KRATIX_WORKFLOW_TYPE environment variable
	WorkflowType() string
	// PromiseName returns the value of the KRATIX_PROMISE_NAME environment variable
	PromiseName() string
	// PipelineName returns the value of the KRATIX_PIPELINE_NAME environment variable
	PipelineName() string
	// PublishStatus updates the status of the provided resource with the provided status
	PublishStatus(resource Resource, status Status) error

	// IsPromiseWorkflow returns true if the workflow is a promise workflow
	IsPromiseWorkflow() bool
	// IsResourceWorkflow returns true if the workflow is a resource workflow
	IsResourceWorkflow() bool
	// IsConfigureAction returns true if the workflow is a configure action
	IsConfigureAction() bool
	// IsDeleteAction returns true if the workflow is a delete action
	IsDeleteAction() bool

	// WriteSuspend suspends the Workflow by writing workflow-control.yaml with suspend: true.
	// Kratix will stop any further pipeline execution and set the current pipeline execution phase to Suspended.
	// If a message is provided, it will be surfaced in the object's status (status.kratix.workflows.pipelines[PIPELINE_NAME].message).
	WriteSuspend(message string) error

	// WriteRetryAfter configures the current pipeline to be retried after the given duration.
	// The duration must be a valid Go duration string (e.g. "5m", "1h30m", "300ms").
	// Kratix will requeue this pipeline after the specified duration and increment
	// the attempt counter in the object's status (status.kratix.workflows.pipelines[PIPELINE_NAME].attempts).
	// If a message is provided, it will be surfaced in the object's status (status.kratix.workflows.pipelines[PIPELINE_NAME].message).
	WriteRetryAfter(duration string, message string) error
}

// ensure SDKInvoker implemented
var _ SDKInvoker = (*KratixSDK)(nil)

const (
	destinationSelectorsFile = "destination-selectors.yaml"
	statusFile               = "status.yaml"
	workflowControlFile      = "workflow-control.yaml"
)

type workflowControl struct {
	Suspend    bool   `json:"suspend,omitempty"`
	RetryAfter string `json:"retryAfter,omitempty"`
	Message    string `json:"message,omitempty"`
}

// KratixSDK implements the SDKInvoker interface for reading and writing
// Kratix workflow data.
type KratixSDK struct {
	outputDir   string
	inputDir    string
	metadataDir string

	inputObject  string
	objectClient ResourceInterface
}

//go:generate go tool counterfeiter . ResourceInterface
type ResourceInterface interface {
	Get(ctx context.Context, name string, options metav1.GetOptions, subresources ...string) (*unstructured.Unstructured, error)
	UpdateStatus(ctx context.Context, obj *unstructured.Unstructured, options metav1.UpdateOptions) (*unstructured.Unstructured, error)
}

// Option configures KratixSDK.
type Option func(*KratixSDK)

// WithInputDir overrides the path to the input directory.
func WithInputDir(p string) Option {
	return func(k *KratixSDK) { k.inputDir = p }
}

// WithInputObject overrides the name of the input object file.
func WithInputObject(p string) Option {
	return func(k *KratixSDK) { k.inputObject = p }
}

func WithMetadataDir(p string) Option {
	return func(k *KratixSDK) { k.metadataDir = p }
}

// WithOutputDir overrides the output directory path.
func WithOutputDir(p string) Option {
	return func(k *KratixSDK) { k.outputDir = p }
}

// WithObjectClient overrides the Kubernetes client for testing
func WithObjectClient(client ResourceInterface) Option {
	return func(k *KratixSDK) { k.objectClient = client }
}

// New creates a KratixSDK with optional configuration overrides.
func New(opts ...Option) *KratixSDK {
	sdk := &KratixSDK{
		inputDir:    "/kratix/input",
		metadataDir: "/kratix/metadata",
		outputDir:   "/kratix/output",
		inputObject: "object.yaml",
	}
	for _, opt := range opts {
		opt(sdk)
	}
	return sdk
}

// ReadResourceInput reads the Input Object YAML and returns a Resource.
func (k *KratixSDK) ReadResourceInput() (Resource, error) {
	data, err := os.ReadFile(filepath.Join(k.inputDir, k.inputObject))
	if err != nil {
		return nil, fmt.Errorf("read object input: %w", err)
	}
	r := &ResourceImpl{}
	if err := yaml.Unmarshal(data, &r.obj.Object); err != nil {
		return nil, fmt.Errorf("unmarshal object: %w", err)
	}
	return r, nil
}

// ReadPromiseInput reads the Input Promise YAML and returns it as a Promise.
func (k *KratixSDK) ReadPromiseInput() (Promise, error) {
	data, err := os.ReadFile(filepath.Join(k.inputDir, k.inputObject))
	if err != nil {
		return nil, fmt.Errorf("read promise input: %w", err)
	}
	p := &v1alpha1.Promise{}
	if err := yaml.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("unmarshal promise: %w", err)
	}
	obj, err := p.ToUnstructured()
	if err != nil {
		return nil, fmt.Errorf("unmarshal promise: %w", err)
	}
	return &PromiseImpl{ResourceImpl: ResourceImpl{obj: *obj}, promise: p}, nil
}

// ReadDestinationSelectors reads destination selectors from file.
func (k *KratixSDK) ReadDestinationSelectors() ([]DestinationSelector, error) {
	data, err := os.ReadFile(filepath.Join(k.metadataDir, destinationSelectorsFile))
	if err != nil {
		return nil, fmt.Errorf("read destination selectors: %w", err)
	}
	var selectors []DestinationSelector
	if err := yaml.Unmarshal(data, &selectors); err != nil {
		return nil, fmt.Errorf("unmarshal destination selectors: %w", err)
	}
	return selectors, nil
}

// ReadStatus reads the status.yaml from the output directory.
func (k *KratixSDK) ReadStatus() (Status, error) {
	data, err := os.ReadFile(filepath.Join(k.metadataDir, statusFile))
	if err != nil {
		return nil, fmt.Errorf("read status: %w", err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("unmarshal status: %w", err)
	}
	return &StatusImpl{data: m}, nil
}

func (k *KratixSDK) write(dir, relPath string, content []byte) error {
	full := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}
	if err := os.WriteFile(full, content, 0o644); err != nil {
		return fmt.Errorf("write output file: %w", err)
	}
	return nil
}

// WriteOutput writes content to the named file under the output directory.
func (k *KratixSDK) WriteOutput(relPath string, content []byte) error {
	return k.write(k.outputDir, relPath, content)
}

// WriteStatus writes the provided Status to status.yaml.
func (k *KratixSDK) WriteStatus(s Status) error {
	sts, ok := s.(*StatusImpl)
	if !ok {
		return fmt.Errorf("unsupported status type %T", s)
	}
	data, err := yaml.Marshal(sts.data)
	if err != nil {
		return fmt.Errorf("marshal status: %w", err)
	}
	return k.write(k.metadataDir, statusFile, data)
}

// WriteDestinationSelectors writes the selectors to destination_selectors.yaml.
func (k *KratixSDK) WriteDestinationSelectors(ds []DestinationSelector) error {
	data, err := yaml.Marshal(ds)
	if err != nil {
		return fmt.Errorf("marshal destination selectors: %w", err)
	}
	return k.write(k.metadataDir, destinationSelectorsFile, data)
}

// WorkflowAction returns the workflow action environment variable.
func (k *KratixSDK) WorkflowAction() string {
	return os.Getenv("KRATIX_WORKFLOW_ACTION")
}

// WorkflowType returns the workflow type environment variable.
func (k *KratixSDK) WorkflowType() string {
	return os.Getenv("KRATIX_WORKFLOW_TYPE")
}

// PromiseName returns the promise name environment variable.
func (k *KratixSDK) PromiseName() string {
	return os.Getenv("KRATIX_PROMISE_NAME")
}

// PipelineName returns the pipeline name environment variable.
func (k *KratixSDK) PipelineName() string {
	return os.Getenv("KRATIX_PIPELINE_NAME")
}

func (k *KratixSDK) getObjectClient(res Resource) (ResourceInterface, error) {
	if k.objectClient != nil {
		return k.objectClient, nil
	}

	gvr := schema.GroupVersionResource{
		Group:    res.GetGroupVersionKind().Group,
		Version:  res.GetGroupVersionKind().Version,
		Resource: os.Getenv("KRATIX_CRD_PLURAL"),
	}
	client, err := helpers.GetK8sClient()
	if err != nil {
		return nil, err
	}
	return client.Resource(gvr).Namespace(res.GetNamespace()), nil
}

// PublishStatus takes a Resource and a Status, and then implements the logic to
// merge the status into the resource and persist it via the Kubernetes API.
// Conditions are merged by type. Kratix managed conditions (Ready, Reconciling,
// Stalled) and observedGeneration cannot be published.
func (k *KratixSDK) PublishStatus(res Resource, incomingStatus Status) error {
	incoming, err := statusAsPlainJSON(incomingStatus.ToMap())
	if err != nil {
		return err
	}
	if err := checkForKratixManagedStatus(incoming); err != nil {
		return err
	}

	objectClient, err := k.getObjectClient(res)
	if err != nil {
		return err
	}

	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		return mergeAndUpdateStatus(context.Background(), objectClient, res.GetName(), incoming)
	})
}

func statusAsPlainJSON(status map[string]any) (map[string]any, error) {
	plainStatus := map[string]any{}
	if status == nil {
		return plainStatus, nil
	}

	statusJSON, err := json.Marshal(status)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal status: %w", err)
	}
	if err := k8sjson.Unmarshal(statusJSON, &plainStatus); err != nil {
		return nil, fmt.Errorf("failed to unmarshal status: %w", err)
	}
	return plainStatus, nil
}

func checkForKratixManagedStatus(incoming map[string]any) error {
	if _, found := incoming["observedGeneration"]; found {
		return fmt.Errorf("'observedGeneration' is a kratix managed status field that cannot be updated via workflows; " +
			"remove 'observedGeneration' from the status passed to PublishStatus")
	}

	for _, conditionType := range []string{"Ready", "Reconciling", "Stalled"} {
		if hasCondition(incoming, conditionType) {
			return fmt.Errorf("'%s' is a kratix managed condition that cannot be updated via workflows; "+
				"remove it from the status passed to PublishStatus", conditionType)
		}
	}
	return nil
}

func hasCondition(status map[string]any, conditionType string) bool {
	conditions, _ := status["conditions"].([]any)
	for _, condition := range conditions {
		if object, ok := condition.(map[string]any); ok && object["type"] == conditionType {
			return true
		}
	}
	return false
}

func mergeAndUpdateStatus(ctx context.Context, objectClient ResourceInterface, name string, incoming map[string]any) error {
	existingObject, err := objectClient.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("failed to get object: %w", err)
	}

	existingStatus, found := existingObject.Object["status"].(map[string]any)
	if !found {
		existingStatus = map[string]any{}
	}

	mergedStatus, err := mergeStatuses(existingStatus, incoming)
	if err != nil {
		return err
	}
	existingObject.Object["status"] = mergedStatus

	if _, err := objectClient.UpdateStatus(ctx, existingObject, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("failed to update status: %w", err)
	}
	return nil
}

// IsPromiseWorkflow returns true if the workflow is a promise workflow
func (k *KratixSDK) IsPromiseWorkflow() bool {
	return k.WorkflowType() == "promise"
}

// IsResourceWorkflow returns true if the workflow is a resource workflow
func (k *KratixSDK) IsResourceWorkflow() bool {
	return k.WorkflowType() == "resource"
}

// IsConfigureAction returns true if the workflow is a configure action
func (k *KratixSDK) IsConfigureAction() bool {
	return k.WorkflowAction() == "configure"
}

// IsDeleteAction returns true if the workflow is a delete action
func (k *KratixSDK) IsDeleteAction() bool {
	return k.WorkflowAction() == "delete"
}

// Suspend suspends the Workflow by writing workflow-control.yaml with suspend: true.
func (k *KratixSDK) WriteSuspend(message string) error {
	return k.writeWorkflowControl(
		workflowControl{
			Suspend: true,
			Message: message,
		})
}

// RetryAfter configures the pipeline to be retried after the given duration.
func (k *KratixSDK) WriteRetryAfter(duration string, message string) error {
	if duration == "" {
		return fmt.Errorf("duration must be provided")
	}
	if _, err := time.ParseDuration(duration); err != nil {
		return fmt.Errorf("invalid duration %q: %w", duration, err)
	}
	return k.writeWorkflowControl(
		workflowControl{
			RetryAfter: duration,
			Message:    message,
		})
}

func (k *KratixSDK) writeWorkflowControl(wc workflowControl) error {
	data, err := yaml.Marshal(wc)
	if err != nil {
		return fmt.Errorf("marshal workflow control: %w", err)
	}
	return k.write(k.metadataDir, workflowControlFile, data)
}
