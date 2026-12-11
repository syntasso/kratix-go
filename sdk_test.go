package kratix_test

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/syntasso/kratix-go"
	kratixgofakes "github.com/syntasso/kratix-go/kratix-gofakes"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var _ = Describe("E2E Tests", func() {
	var (
		sdk              *kratix.KratixSDK
		outputDir        string
		metadataDir      string
		mockObjectClient *kratixgofakes.FakeResourceInterface
	)

	BeforeEach(func() {
		var err error
		outputDir, err = os.MkdirTemp("", "kratix-e2e-test")
		Expect(err).ToNot(HaveOccurred())

		metadataDir, err = os.MkdirTemp("", "kratix-e2e-test")
		Expect(err).ToNot(HaveOccurred())

		mockObjectClient = &kratixgofakes.FakeResourceInterface{}

		sdk = kratix.New(
			kratix.WithInputDir("assets/input"),
			kratix.WithInputObject("resource.yaml"),
			kratix.WithOutputDir(outputDir),
			kratix.WithMetadataDir(metadataDir),
			kratix.WithObjectClient(mockObjectClient),
		)

		copyAssetsToMetadata(metadataDir)
	})

	AfterEach(func() {
		os.RemoveAll(outputDir)
		os.RemoveAll(metadataDir)
	})

	Describe("Accessing the environment variables", func() {
		BeforeEach(func() {
			os.Setenv("KRATIX_WORKFLOW_ACTION", "create")
			os.Setenv("KRATIX_WORKFLOW_TYPE", "resource")
			os.Setenv("KRATIX_PROMISE_NAME", "my-promise")
			os.Setenv("KRATIX_PIPELINE_NAME", "my-pipeline")
		})

		It("returns the correct values", func() {
			Expect(sdk.WorkflowAction()).To(Equal("create"))
			Expect(sdk.WorkflowType()).To(Equal("resource"))
			Expect(sdk.PromiseName()).To(Equal("my-promise"))
			Expect(sdk.PipelineName()).To(Equal("my-pipeline"))
		})
	})

	Describe("An example workflow", func() {
		It("may use all the functions in the SDK", func() {
			By("reading files", func() {
				By("reading the resource input", func() {
					resource, err := sdk.ReadResourceInput()
					Expect(err).ToNot(HaveOccurred())
					Expect(resource).ToNot(BeNil())

					By("accessing resource properties", func() {
						Expect(resource.GetName()).To(Equal("my-resource"))
						Expect(resource.GetNamespace()).To(Equal("my-namespace"))

						gvk := resource.GetGroupVersionKind()
						Expect(gvk.Kind).To(Equal("MyResource"))
						Expect(gvk.Version).To(Equal("v1"))

						Expect(resource.GetLabels()).To(SatisfyAll(
							HaveKeyWithValue("app", "my-app"),
							HaveKeyWithValue("environment", "test"),
						))
						Expect(resource.GetAnnotations()).To(SatisfyAll(
							HaveKeyWithValue("description", "Example resource for e2e testing"),
						))
					})

					By("accessing nested spec values", func() {
						testCases := []struct {
							path     string
							expected any
						}{
							{path: "metadata.name", expected: "my-resource"},
							{path: "spec.replicas", expected: float64(3)},
							{path: "spec.dbConfig.size", expected: "large"},
							{path: "spec.dbConfig.type", expected: "postgres"},
						}

						for _, tc := range testCases {
							value, err := resource.GetValue(tc.path)
							Expect(err).ToNot(HaveOccurred())
							Expect(value).To(Equal(tc.expected))
						}
					})

					By("accessing status information", func() {
						status, err := resource.GetStatus()
						Expect(err).ToNot(HaveOccurred())
						Expect(status.Get("phase")).To(Equal("Running"))
						Expect(status.Get("conditions")).To(Equal([]any{
							map[string]any{
								"type":               "Ready",
								"status":             "True",
								"lastTransitionTime": "2024-01-01T12:00:00Z",
							},
						}))
					})
				})

				By("reading the status file", func() {
					status, err := sdk.ReadStatus()
					Expect(err).ToNot(HaveOccurred())
					Expect(status.Get("message")).To(Equal("input status"))
					Expect(status.Get("map")).To(Equal(map[string]any{
						"key":        "value",
						"anotherKey": "another-value",
					}))
				})

				By("reading the destination selectors", func() {
					destinationSelectors, err := sdk.ReadDestinationSelectors()
					Expect(err).ToNot(HaveOccurred())
					Expect(destinationSelectors).ToNot(BeNil())
					Expect(destinationSelectors[0].Directory).To(Equal("foo/bar"))
					Expect(destinationSelectors[0].MatchLabels).To(Equal(map[string]string{"app": "my-app"}))
				})
			})

			By("writing files", func() {
				By("writing to the output directory, creating any nested directories", func() {
					err := sdk.WriteOutput("foo/bar/output.yaml", []byte("output"))
					Expect(err).ToNot(HaveOccurred())
					content := readFileContent(outputDir, "foo/bar/output.yaml")
					Expect(string(content)).To(Equal("output"))
				})

				By("writing to the destination selectors yaml", func() {
					err := sdk.WriteDestinationSelectors([]kratix.DestinationSelector{{
						Directory:   "foo/bar",
						MatchLabels: map[string]string{"app": "new-app"},
					}})
					Expect(err).ToNot(HaveOccurred())

					content := readFileContent(metadataDir, "destination-selectors.yaml")
					Expect(content).To(MatchYAML("[{directory: foo/bar, matchLabels: {app: new-app}}]"))
				})

				By("writing to the status yaml", func() {
					status := &kratix.StatusImpl{}
					status.Set("nested.field", "nested-value")
					status.Set("message", "status from metadata")

					Expect(sdk.WriteStatus(status)).To(Succeed())
					content := readFileContent(metadataDir, "status.yaml")
					Expect(content).To(MatchYAML(`{nested: {field: nested-value}, message: "status from metadata"}`))
				})
			})

			By("publishing status", func() {
				resource, err := sdk.ReadResourceInput()
				Expect(err).ToNot(HaveOccurred())
				Expect(resource).ToNot(BeNil())

				existingObject := resource.ToUnstructured()
				mockObjectClient.GetReturns(existingObject.DeepCopy(), nil)

				status := &kratix.StatusImpl{}
				status.Set("nested.field", "nested-value")
				status.Set("message", "hello from publish")

				Expect(sdk.PublishStatus(resource, status)).To(Succeed())

				Expect(mockObjectClient.GetCallCount()).To(Equal(1))
				_, resourceName, _, _ := mockObjectClient.GetArgsForCall(0)
				Expect(resourceName).To(Equal("my-resource"))

				Expect(mockObjectClient.UpdateStatusCallCount()).To(Equal(1))
				_, updatedObject, _ := mockObjectClient.UpdateStatusArgsForCall(0)
				Expect(updatedObject.Object["status"]).To(SatisfyAll(
					HaveKeyWithValue("phase", "Running"),
					HaveKeyWithValue("nested", HaveKeyWithValue("field", "nested-value")),
					HaveKeyWithValue("message", "hello from publish"),
				))
			})
		})
	})

	When("the input object is a promise", func() {
		BeforeEach(func() {
			sdk = kratix.New(
				kratix.WithInputDir("assets/input"),
				kratix.WithInputObject("promise.yaml"),
				kratix.WithOutputDir(outputDir),
				kratix.WithMetadataDir(metadataDir),
			)
		})

		It("can read the promise input", func() {
			var promise kratix.Promise

			By("reading the promise input", func() {
				var err error
				promise, err = sdk.ReadPromiseInput()
				Expect(err).ToNot(HaveOccurred())
				Expect(promise).ToNot(BeNil())
			})

			By("accessing promise properties", func() {
				Expect(promise.GetName()).To(Equal("my-promise"))
				Expect(promise.GetNamespace()).To(Equal(""))
				Expect(promise.GetGroupVersionKind()).To(Equal(schema.GroupVersionKind{
					Group:   "platform.kratix.io",
					Version: "v1alpha1",
					Kind:    "Promise",
				}))
				Expect(promise.GetLabels()).To(SatisfyAll(
					HaveKeyWithValue("kratix.io/promise-version", "v0.1.0"),
				))
				Expect(promise.GetAnnotations()).To(SatisfyAll(
					HaveKeyWithValue("some-annotation", "some-value"),
				))
			})

			By("accessing promise status", func() {
				status, err := promise.GetStatus()
				Expect(err).ToNot(HaveOccurred())
				Expect(status.Get("workflowsSucceeded")).To(Equal(1))
			})

			By("accessing the promise object", func() {
				kratixPromise := promise.GetPromise()
				Expect(kratixPromise.Spec.RequiredPromises).To(HaveLen(1))
				Expect(kratixPromise.Spec.Workflows.Resource.Configure).To(HaveLen(1))
			})
		})
	})

	Describe("PublishStatus", func() {
		var resource kratix.Resource

		BeforeEach(func() {
			var err error
			resource, err = sdk.ReadResourceInput()
			Expect(err).NotTo(HaveOccurred())

			mockObjectClient.GetReturns(&unstructured.Unstructured{Object: map[string]any{
				"metadata": map[string]any{"name": "my-resource", "resourceVersion": "5"},
				"status": map[string]any{
					"observedGeneration": int64(2),
					"conditions": []any{
						map[string]any{"type": "Ready", "status": "True", "reason": "Ready"},
						map[string]any{"type": "ConfigureWorkflowCompleted", "status": "True", "reason": "PipelinesExecutedSuccessfully"},
						map[string]any{"type": "DatabaseReady", "status": "False", "reason": "Creating"},
					},
				},
			}}, nil)
		})

		It("keeps the existing Kratix conditions when the pipeline publishes a custom condition", func() {
			status := kratix.NewStatusFromMap(map[string]any{
				"conditions": []any{
					map[string]any{"type": "BackupReady", "status": "True", "reason": "BackupTaken"},
				},
			})

			Expect(sdk.PublishStatus(resource, status)).To(Succeed())

			Expect(mockObjectClient.UpdateStatusCallCount()).To(Equal(1))
			_, updatedObject, _ := mockObjectClient.UpdateStatusArgsForCall(0)
			Expect(updatedObject.GetResourceVersion()).To(Equal("5"))
			Expect(updatedObject.Object["status"]).To(HaveKeyWithValue("observedGeneration", int64(2)))
			Expect(updatedObject.Object["status"]).To(HaveKeyWithValue("conditions", ConsistOf(
				HaveKeyWithValue("type", "Ready"),
				HaveKeyWithValue("type", "ConfigureWorkflowCompleted"),
				HaveKeyWithValue("type", "DatabaseReady"),
				HaveKeyWithValue("type", "BackupReady"),
			)))
		})

		It("replaces an existing condition with the same type", func() {
			status := kratix.NewStatusFromMap(map[string]any{
				"conditions": []any{
					map[string]any{"type": "DatabaseReady", "status": "True", "reason": "Created"},
				},
			})

			Expect(sdk.PublishStatus(resource, status)).To(Succeed())

			_, updatedObject, _ := mockObjectClient.UpdateStatusArgsForCall(0)
			Expect(updatedObject.Object["status"]).To(HaveKeyWithValue("conditions", ConsistOf(
				HaveKeyWithValue("type", "Ready"),
				HaveKeyWithValue("type", "ConfigureWorkflowCompleted"),
				SatisfyAll(HaveKeyWithValue("type", "DatabaseReady"), HaveKeyWithValue("status", "True")),
			)))
		})

		It("gets the object again and retries when the update conflicts", func() {
			conflictError := apierrors.NewConflict(schema.GroupResource{Resource: "myresources"}, "my-resource", nil)
			mockObjectClient.UpdateStatusReturnsOnCall(0, nil, conflictError)

			Expect(sdk.PublishStatus(resource, kratix.NewStatusFromMap(map[string]any{"message": "hello"}))).To(Succeed())

			Expect(mockObjectClient.GetCallCount()).To(Equal(2))
			Expect(mockObjectClient.UpdateStatusCallCount()).To(Equal(2))
		})

		It("returns an error and writes nothing when the status has a Ready condition", func() {
			status := kratix.NewStatusFromMap(map[string]any{
				"conditions": []any{
					map[string]any{"type": "Ready", "status": "False", "reason": "Broken"},
				},
			})

			Expect(sdk.PublishStatus(resource, status)).To(MatchError(
				"'Ready' is a kratix managed condition that cannot be updated via workflows; " +
					"remove it from the status passed to PublishStatus"))
			Expect(mockObjectClient.UpdateStatusCallCount()).To(Equal(0))
		})

		It("returns an error when the status has a Reconciling condition", func() {
			status := kratix.NewStatusFromMap(map[string]any{
				"conditions": []any{map[string]any{"type": "Reconciling", "status": "True"}},
			})

			Expect(sdk.PublishStatus(resource, status)).To(MatchError(ContainSubstring("'Reconciling' is a kratix managed condition")))
			Expect(mockObjectClient.UpdateStatusCallCount()).To(Equal(0))
		})

		It("returns an error when the status has a Stalled condition", func() {
			status := kratix.NewStatusFromMap(map[string]any{
				"conditions": []any{map[string]any{"type": "Stalled", "status": "True"}},
			})

			Expect(sdk.PublishStatus(resource, status)).To(MatchError(ContainSubstring("'Stalled' is a kratix managed condition")))
			Expect(mockObjectClient.UpdateStatusCallCount()).To(Equal(0))
		})

		It("returns an error when a Ready condition is passed in a typed slice", func() {
			status := kratix.NewStatusFromMap(map[string]any{
				"conditions": []map[string]any{{"type": "Ready", "status": "False"}},
			})

			Expect(sdk.PublishStatus(resource, status)).To(MatchError(ContainSubstring("'Ready' is a kratix managed condition")))
			Expect(mockObjectClient.UpdateStatusCallCount()).To(Equal(0))
		})

		It("merges conditions passed as metav1.Condition structs", func() {
			status := kratix.NewStatusFromMap(map[string]any{
				"conditions": []metav1.Condition{{Type: "BackupReady", Status: metav1.ConditionTrue, Reason: "BackupTaken"}},
			})

			Expect(sdk.PublishStatus(resource, status)).To(Succeed())

			_, updatedObject, _ := mockObjectClient.UpdateStatusArgsForCall(0)
			Expect(updatedObject.Object["status"]).To(HaveKeyWithValue("conditions", ConsistOf(
				HaveKeyWithValue("type", "Ready"),
				HaveKeyWithValue("type", "ConfigureWorkflowCompleted"),
				HaveKeyWithValue("type", "DatabaseReady"),
				SatisfyAll(HaveKeyWithValue("type", "BackupReady"), HaveKeyWithValue("status", "True")),
			)))
		})

		It("keeps the existing status when the status is empty", func() {
			Expect(sdk.PublishStatus(resource, kratix.NewStatusFromMap(nil))).To(Succeed())

			_, updatedObject, _ := mockObjectClient.UpdateStatusArgsForCall(0)
			Expect(updatedObject.Object["status"]).To(HaveKeyWithValue("observedGeneration", int64(2)))
			Expect(updatedObject.Object["status"]).To(HaveKeyWithValue("conditions", HaveLen(3)))
		})

		It("returns an error and writes nothing when the status has observedGeneration", func() {
			status := kratix.NewStatusFromMap(map[string]any{"observedGeneration": 3})

			Expect(sdk.PublishStatus(resource, status)).To(MatchError(
				"'observedGeneration' is a kratix managed status field that cannot be updated via workflows; " +
					"remove 'observedGeneration' from the status passed to PublishStatus"))
			Expect(mockObjectClient.UpdateStatusCallCount()).To(Equal(0))
		})
	})

	Describe("workflow-control.yaml file", func() {
		Describe("WriteSuspend", func() {
			It("writes workflow-control.yaml with suspend: true", func() {
				Expect(sdk.WriteSuspend("")).To(Succeed())
				content := readFileContent(metadataDir, "workflow-control.yaml")
				Expect(content).To(MatchYAML(`{suspend: true}`))
			})

			It("includes the message when provided", func() {
				Expect(sdk.WriteSuspend("waiting for dependency")).To(Succeed())
				content := readFileContent(metadataDir, "workflow-control.yaml")
				Expect(content).To(MatchYAML(`{suspend: true, message: waiting for dependency}`))
			})
		})

		Describe("WriteRetryAfter", func() {
			It("writes workflow-control.yaml with retryAfter", func() {
				Expect(sdk.WriteRetryAfter("5m", "")).To(Succeed())
				content := readFileContent(metadataDir, "workflow-control.yaml")
				Expect(content).To(MatchYAML(`{retryAfter: 5m}`))
			})

			It("includes the message when provided", func() {
				Expect(sdk.WriteRetryAfter("1h30m", "configmap not found yet")).To(Succeed())
				content := readFileContent(metadataDir, "workflow-control.yaml")
				Expect(content).To(MatchYAML(`{retryAfter: 1h30m, message: configmap not found yet}`))
			})

			It("returns an error when duration is empty", func() {
				Expect(sdk.WriteRetryAfter("", "")).To(MatchError("duration must be provided"))
			})

			It("returns an error when duration is not valid", func() {
				Expect(sdk.WriteRetryAfter("0.5hour", "")).To(MatchError(ContainSubstring("invalid duration")))
				Expect(sdk.WriteRetryAfter("11d", "")).To(MatchError(ContainSubstring("invalid duration")))
			})
		})
	})

	Describe("Workflow type and action helpers", func() {
		Describe("IsPromiseWorkflow", func() {
			It("returns true when workflow type is promise", func() {
				os.Setenv("KRATIX_WORKFLOW_TYPE", "promise")
				Expect(sdk.IsPromiseWorkflow()).To(BeTrue())
			})

			It("returns false when workflow type is not promise", func() {
				os.Setenv("KRATIX_WORKFLOW_TYPE", "resource")
				Expect(sdk.IsPromiseWorkflow()).To(BeFalse())
			})
		})

		Describe("IsResourceWorkflow", func() {
			It("returns true when workflow type is resource", func() {
				os.Setenv("KRATIX_WORKFLOW_TYPE", "resource")
				Expect(sdk.IsResourceWorkflow()).To(BeTrue())
			})

			It("returns false when workflow type is not resource", func() {
				os.Setenv("KRATIX_WORKFLOW_TYPE", "promise")
				Expect(sdk.IsResourceWorkflow()).To(BeFalse())
			})
		})

		Describe("IsConfigureAction", func() {
			It("returns true when workflow action is configure", func() {
				os.Setenv("KRATIX_WORKFLOW_ACTION", "configure")
				Expect(sdk.IsConfigureAction()).To(BeTrue())
			})

			It("returns false when workflow action is not configure", func() {
				os.Setenv("KRATIX_WORKFLOW_ACTION", "delete")
				Expect(sdk.IsConfigureAction()).To(BeFalse())
			})
		})

		Describe("IsDeleteAction", func() {
			It("returns true when workflow action is delete", func() {
				os.Setenv("KRATIX_WORKFLOW_ACTION", "delete")
				Expect(sdk.IsDeleteAction()).To(BeTrue())
			})

			It("returns false when workflow action is not delete", func() {
				os.Setenv("KRATIX_WORKFLOW_ACTION", "configure")
				Expect(sdk.IsDeleteAction()).To(BeFalse())
			})
		})
	})
})

func readFileContent(baseDir, relativePath string) []byte {
	GinkgoHelper()
	fullpath := filepath.Join(baseDir, relativePath)
	content, err := os.ReadFile(fullpath)
	Expect(err).ToNot(HaveOccurred())
	return content
}

func copyAssetsToMetadata(metadataDir string) {
	GinkgoHelper()
	assetsDir := "assets/metadata"
	filesInDir, err := os.ReadDir(assetsDir)
	Expect(err).ToNot(HaveOccurred())
	for _, file := range filesInDir {
		if file.IsDir() {
			continue
		}
		input, err := os.ReadFile(filepath.Join(assetsDir, file.Name()))
		Expect(err).ToNot(HaveOccurred())
		err = os.WriteFile(filepath.Join(metadataDir, file.Name()), input, 0644)
		Expect(err).ToNot(HaveOccurred())
	}
}
