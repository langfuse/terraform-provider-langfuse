package provider

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/golang/mock/gomock"

	"github.com/langfuse/terraform-provider-langfuse/internal/langfuse"
	"github.com/langfuse/terraform-provider-langfuse/internal/langfuse/mocks"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	resschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestOrganizationResourceMetadata(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := NewOrganizationResource().(*organizationResource)

	var resp resource.MetadataResponse
	r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "langfuse"}, &resp)

	expected := "langfuse_organization"
	if resp.TypeName != expected {
		t.Fatalf("unexpected type name. got %q, want %q", resp.TypeName, expected)
	}
}

func TestOrganizationResourceSchema(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	r := NewOrganizationResource().(*organizationResource)

	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics from Schema: %v", schemaResp.Diagnostics)
	}

	if diags := schemaResp.Schema.ValidateImplementation(ctx); diags.HasError() {
		t.Fatalf("schema implementation validation failed: %v", diags)
	}

	idAttrRaw, ok := schemaResp.Schema.Attributes["id"]
	if !ok {
		t.Fatalf("schema is missing mandatory 'id' attribute")
	}

	idAttr, ok := idAttrRaw.(resschema.StringAttribute)
	if !ok {
		t.Fatalf("'id' attribute is not a string attribute as expected")
	}

	if !idAttr.Computed {
		t.Fatalf("'id' attribute must be Computed=true")
	}
	if len(idAttr.PlanModifiers) != 1 {
		t.Fatalf("'id' attribute must have exactly one plan modifier, got %d", len(idAttr.PlanModifiers))
	}
	if reflect.TypeOf(idAttr.PlanModifiers[0]) != reflect.TypeOf(stringplanmodifier.UseStateForUnknown()) {
		t.Fatalf("'id' attribute must use UseStateForUnknown plan modifier")
	}

	nameAttrRaw, ok := schemaResp.Schema.Attributes["name"]
	if !ok {
		t.Fatalf("schema is missing mandatory 'name' attribute")
	}

	nameAttr, ok := nameAttrRaw.(resschema.StringAttribute)
	if !ok {
		t.Fatalf("'name' attribute is not a string attribute as expected")
	}

	if !nameAttr.Required {
		t.Fatalf("'name' attribute must be Required=true")
	}
}

func TestOrganizationResourceCRUD(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	ctx := context.Background()

	r := NewOrganizationResource().(*organizationResource)

	clientFactory := mocks.NewMockClientFactory(ctrl)

	var resourceSchema resschema.Schema
	t.Run("Configure", func(t *testing.T) {
		var configureResp resource.ConfigureResponse
		r.Configure(ctx, resource.ConfigureRequest{ProviderData: clientFactory}, &configureResp)

		if configureResp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics from Configure: %v", configureResp.Diagnostics)
		}

		if r.AdminClient == nil {
			t.Fatalf("Configure did not populate AdminClient on the resource")
		}

		var schemaResp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
		if schemaResp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics from Schema: %v", schemaResp.Diagnostics)
		}
		resourceSchema = schemaResp.Schema
	})

	createName := "Acme Inc"
	createMetadata := map[string]string{"environment": "test", "team": "platform"}
	var createResp resource.CreateResponse
	t.Run("Create", func(t *testing.T) {
		clientFactory.AdminClient.EXPECT().
			CreateOrganization(ctx, &langfuse.CreateOrganizationRequest{
				Name:     createName,
				Metadata: createMetadata,
			}).
			Return(&langfuse.Organization{
				ID:       "org-123",
				Name:     createName,
				Metadata: createMetadata,
			}, nil)

		metadataValue := tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{
			"environment": tftypes.NewValue(tftypes.String, "test"),
			"team":        tftypes.NewValue(tftypes.String, "platform"),
		})

		createConfig := tfsdk.Config{
			Raw: buildObjectValue(map[string]tftypes.Value{
				"id":       tftypes.NewValue(tftypes.String, nil),
				"name":     tftypes.NewValue(tftypes.String, createName),
				"metadata": metadataValue,
			}),
			Schema: resourceSchema,
		}

		createResp.State.Schema = resourceSchema

		r.Create(ctx, resource.CreateRequest{Config: createConfig}, &createResp)

		if createResp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics from Create: %v", createResp.Diagnostics)
		}
	})

	var readResp resource.ReadResponse
	t.Run("Read", func(t *testing.T) {
		clientFactory.AdminClient.EXPECT().
			GetOrganization(ctx, "org-123").
			Return(&langfuse.Organization{
				ID:       "org-123",
				Name:     createName,
				Metadata: createMetadata,
			}, nil)

		readResp.State.Schema = resourceSchema

		r.Read(ctx, resource.ReadRequest{State: createResp.State}, &readResp)

		if readResp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics from Read: %v", readResp.Diagnostics)
		}
	})

	var updateResp resource.UpdateResponse
	t.Run("Update", func(t *testing.T) {
		newName := "Acme Corporation"
		newMetadata := map[string]string{"environment": "production", "team": "platform", "version": "2.0"}
		clientFactory.AdminClient.EXPECT().
			UpdateOrganization(ctx, "org-123", &langfuse.UpdateOrganizationRequest{
				Name:     newName,
				Metadata: newMetadata,
			}).
			Return(&langfuse.Organization{
				ID:       "org-123",
				Name:     newName,
				Metadata: newMetadata,
			}, nil)

		newMetadataValue := tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{
			"environment": tftypes.NewValue(tftypes.String, "production"),
			"team":        tftypes.NewValue(tftypes.String, "platform"),
			"version":     tftypes.NewValue(tftypes.String, "2.0"),
		})

		updateConfig := tfsdk.Config{
			Raw: buildObjectValue(map[string]tftypes.Value{
				"id":       tftypes.NewValue(tftypes.String, "org-123"),
				"name":     tftypes.NewValue(tftypes.String, newName),
				"metadata": newMetadataValue,
			}),
			Schema: resourceSchema,
		}

		updateResp.State.Schema = resourceSchema

		r.Update(ctx, resource.UpdateRequest{Config: updateConfig, State: readResp.State}, &updateResp)

		if updateResp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics from Update: %v", updateResp.Diagnostics)
		}
	})

	t.Run("Delete", func(t *testing.T) {
		clientFactory.AdminClient.EXPECT().
			DeleteOrganization(ctx, "org-123").
			Return(nil)

		var deleteResp resource.DeleteResponse
		deleteResp.State.Schema = resourceSchema

		r.Delete(ctx, resource.DeleteRequest{State: updateResp.State}, &deleteResp)

		if deleteResp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics from Delete: %v", deleteResp.Diagnostics)
		}
	})

	t.Run("ImportState", func(t *testing.T) {
		importID := "org-456"
		importName := "Imported Organization"
		importMetadata := map[string]string{"imported": "true", "source": "external"}

		clientFactory.AdminClient.EXPECT().
			GetOrganization(ctx, importID).
			Return(&langfuse.Organization{
				ID:       importID,
				Name:     importName,
				Metadata: importMetadata,
			}, nil)

		var importResp resource.ImportStateResponse
		importResp.State.Schema = resourceSchema

		r.ImportState(ctx, resource.ImportStateRequest{ID: importID}, &importResp)

		if importResp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics from ImportState: %v", importResp.Diagnostics)
		}

		// Verify that the state was set correctly
		var orgModel organizationResourceModel
		diags := importResp.State.Get(ctx, &orgModel)
		if diags.HasError() {
			t.Fatalf("unexpected diagnostics getting organization model from imported state: %v", diags)
		}

		if orgModel.ID.ValueString() != importID {
			t.Fatalf("unexpected ID in imported state. got %q, want %q", orgModel.ID.ValueString(), importID)
		}

		if orgModel.Name.ValueString() != importName {
			t.Fatalf("unexpected name in imported state. got %q, want %q", orgModel.Name.ValueString(), importName)
		}

		// Verify metadata
		if orgModel.Metadata.IsNull() {
			t.Fatalf("metadata should not be null in imported state")
		}

		var actualMetadata map[string]string
		diags = orgModel.Metadata.ElementsAs(ctx, &actualMetadata, false)
		if diags.HasError() {
			t.Fatalf("unexpected diagnostics extracting metadata: %v", diags)
		}

		if len(actualMetadata) != len(importMetadata) {
			t.Fatalf("unexpected metadata length. got %d, want %d", len(actualMetadata), len(importMetadata))
		}

		for key, expectedValue := range importMetadata {
			if actualValue, exists := actualMetadata[key]; !exists || actualValue != expectedValue {
				t.Fatalf("unexpected metadata for key %q. got %q, want %q", key, actualValue, expectedValue)
			}
		}
	})
}

func TestOrganizationResourceDeleteRetriesWhileProjectsClear(t *testing.T) {
	t.Parallel()

	// The client surfaces the API's 400 body verbatim (see internal/langfuse/utils.go).
	pendingDeletionErr := errors.New(
		`request failed with status code 400, response body: ` +
			`{"error":"Cannot delete organization with existing projects",` +
			`"message":"Deletion of your projects is still being processed, please try deleting the organization later"}`,
	)
	activeProjectsErr := errors.New(
		`request failed with status code 400, response body: ` +
			`{"error":"Cannot delete organization with existing projects",` +
			`"message":"Please delete or transfer all projects before deleting the organization."}`,
	)

	// Each subtest builds its own resource so the delete timing lives on the
	// instance rather than in shared package state.
	setup := func(t *testing.T, timeout time.Duration) (*organizationResource, *mocks.MockAdminClient, resource.DeleteRequest, resschema.Schema) {
		t.Helper()

		ctrl := gomock.NewController(t)
		t.Cleanup(ctrl.Finish)

		ctx := context.Background()
		r := NewOrganizationResource().(*organizationResource)
		r.deleteTimeout = timeout
		r.deletePollInterval = time.Millisecond
		clientFactory := mocks.NewMockClientFactory(ctrl)

		var configureResp resource.ConfigureResponse
		r.Configure(ctx, resource.ConfigureRequest{ProviderData: clientFactory}, &configureResp)
		if configureResp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics from Configure: %v", configureResp.Diagnostics)
		}

		var schemaResp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
		resourceSchema := schemaResp.Schema

		state := tfsdk.State{
			Raw: buildObjectValue(map[string]tftypes.Value{
				"id":       tftypes.NewValue(tftypes.String, "org-123"),
				"name":     tftypes.NewValue(tftypes.String, "Acme Inc"),
				"metadata": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{}),
			}),
			Schema: resourceSchema,
		}

		return r, clientFactory.AdminClient, resource.DeleteRequest{State: state}, resourceSchema
	}

	t.Run("retries while project deletion is pending then succeeds", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		r, adminClient, req, resourceSchema := setup(t, 5*time.Second)
		gomock.InOrder(
			adminClient.EXPECT().DeleteOrganization(ctx, "org-123").Return(pendingDeletionErr),
			adminClient.EXPECT().DeleteOrganization(ctx, "org-123").Return(pendingDeletionErr),
			adminClient.EXPECT().DeleteOrganization(ctx, "org-123").Return(nil),
		)

		var deleteResp resource.DeleteResponse
		deleteResp.State.Schema = resourceSchema
		r.Delete(ctx, req, &deleteResp)

		if deleteResp.Diagnostics.HasError() {
			t.Fatalf("expected Delete to succeed once projects cleared, got: %v", deleteResp.Diagnostics)
		}
	})

	t.Run("errors without retrying when projects are still active", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		r, adminClient, req, resourceSchema := setup(t, 5*time.Second)
		adminClient.EXPECT().DeleteOrganization(ctx, "org-123").Return(activeProjectsErr).Times(1)

		var deleteResp resource.DeleteResponse
		deleteResp.State.Schema = resourceSchema
		r.Delete(ctx, req, &deleteResp)

		if !deleteResp.Diagnostics.HasError() {
			t.Fatalf("expected Delete to error when projects are not scheduled for deletion, got no error diagnostics")
		}
	})

	t.Run("treats an already deleted organization as deleted", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		r, adminClient, req, resourceSchema := setup(t, 5*time.Second)
		adminClient.EXPECT().DeleteOrganization(ctx, "org-123").
			Return(&langfuse.APIError{StatusCode: 404, Body: `{"error":"Organization not found"}`}).Times(1)

		var deleteResp resource.DeleteResponse
		deleteResp.State.Schema = resourceSchema
		r.Delete(ctx, req, &deleteResp)

		if deleteResp.Diagnostics.HasError() {
			t.Fatalf("expected Delete to succeed for an organization that no longer exists, got: %v", deleteResp.Diagnostics)
		}
	})

	t.Run("errors instead of orphaning when projects never clear", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		r, adminClient, req, resourceSchema := setup(t, time.Nanosecond) // force a timeout after the first attempt
		adminClient.EXPECT().DeleteOrganization(ctx, "org-123").Return(pendingDeletionErr)

		var deleteResp resource.DeleteResponse
		deleteResp.State.Schema = resourceSchema
		r.Delete(ctx, req, &deleteResp)

		if !deleteResp.Diagnostics.HasError() {
			t.Fatalf("expected Delete to error on timeout so the org stays in state, got no error diagnostics")
		}
	})
}

func TestOrganizationResourceSchemaTimeouts(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := NewOrganizationResource().(*organizationResource)

	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	blockRaw, ok := schemaResp.Schema.Blocks["timeouts"]
	if !ok {
		t.Fatalf("schema is missing the 'timeouts' block")
	}
	block, ok := blockRaw.(resschema.SingleNestedBlock)
	if !ok {
		t.Fatalf("'timeouts' is not a single nested block, got %T", blockRaw)
	}

	// Only delete waits on anything, so it is the only configurable timeout.
	if len(block.Attributes) != 1 {
		t.Fatalf("'timeouts' must expose exactly one attribute, got %d", len(block.Attributes))
	}
	deleteAttr, ok := block.Attributes["delete"].(resschema.StringAttribute)
	if !ok {
		t.Fatalf("'timeouts.delete' is missing or not a string attribute")
	}
	if !deleteAttr.Optional {
		t.Fatalf("'timeouts.delete' must be Optional=true")
	}
}

func TestOrganizationResourceDeleteTimeout(t *testing.T) {
	t.Parallel()

	pendingDeletionErr := errors.New(
		`request failed with status code 400, response body: ` +
			`{"error":"Cannot delete organization with existing projects",` +
			`"message":"Deletion of your projects is still being processed, please try deleting the organization later"}`,
	)

	// setup builds a resource whose built-in default is resourceDefault and a
	// state whose timeouts block sets delete to configured ("" for no block).
	setup := func(t *testing.T, resourceDefault time.Duration, configured string) (*organizationResource, *mocks.MockAdminClient, resource.DeleteRequest, resschema.Schema) {
		t.Helper()

		ctrl := gomock.NewController(t)
		t.Cleanup(ctrl.Finish)

		ctx := context.Background()
		r := NewOrganizationResource().(*organizationResource)
		r.deleteTimeout = resourceDefault
		r.deletePollInterval = time.Millisecond
		clientFactory := mocks.NewMockClientFactory(ctrl)

		var configureResp resource.ConfigureResponse
		r.Configure(ctx, resource.ConfigureRequest{ProviderData: clientFactory}, &configureResp)
		if configureResp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics from Configure: %v", configureResp.Diagnostics)
		}

		var schemaResp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
		resourceSchema := schemaResp.Schema

		state := tfsdk.State{
			Raw: buildObjectValue(map[string]tftypes.Value{
				"id":       tftypes.NewValue(tftypes.String, "org-123"),
				"name":     tftypes.NewValue(tftypes.String, "Acme Inc"),
				"metadata": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{}),
				"timeouts": organizationTimeoutsValue(configured),
			}),
			Schema: resourceSchema,
		}

		return r, clientFactory.AdminClient, resource.DeleteRequest{State: state}, resourceSchema
	}

	t.Run("default is long enough for a few projects on a default server", func(t *testing.T) {
		t.Parallel()

		r := NewOrganizationResource().(*organizationResource)
		if r.deleteTimeout != 30*time.Minute {
			t.Fatalf("unexpected default delete timeout. got %s, want 30m0s", r.deleteTimeout)
		}
	})

	t.Run("configured timeout extends the wait beyond the default", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		// The default would time out after the first attempt; the block must win.
		r, adminClient, req, resourceSchema := setup(t, time.Nanosecond, "5s")
		gomock.InOrder(
			adminClient.EXPECT().DeleteOrganization(ctx, "org-123").Return(pendingDeletionErr),
			adminClient.EXPECT().DeleteOrganization(ctx, "org-123").Return(pendingDeletionErr),
			adminClient.EXPECT().DeleteOrganization(ctx, "org-123").Return(nil),
		)

		var deleteResp resource.DeleteResponse
		deleteResp.State.Schema = resourceSchema
		r.Delete(ctx, req, &deleteResp)

		if deleteResp.Diagnostics.HasError() {
			t.Fatalf("expected the configured timeout to allow retries, got: %v", deleteResp.Diagnostics)
		}
	})

	t.Run("configured timeout shortens the wait below the default", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		// The default would keep retrying; the block must cut the wait short.
		r, adminClient, req, resourceSchema := setup(t, time.Hour, "1ns")
		adminClient.EXPECT().DeleteOrganization(ctx, "org-123").Return(pendingDeletionErr).Times(1)

		var deleteResp resource.DeleteResponse
		deleteResp.State.Schema = resourceSchema
		r.Delete(ctx, req, &deleteResp)

		if !deleteResp.Diagnostics.HasError() {
			t.Fatalf("expected Delete to time out with the configured timeout, got no error diagnostics")
		}
		detail := deleteResp.Diagnostics.Errors()[0].Detail()
		if !strings.Contains(detail, "timed out after 1ns") {
			t.Fatalf("timeout error must report the configured timeout, got: %s", detail)
		}
		if !strings.Contains(detail, "timeouts block") {
			t.Fatalf("timeout error must point at the timeouts block, got: %s", detail)
		}
	})

	t.Run("unparseable timeout fails before calling the API", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		r, _, req, resourceSchema := setup(t, time.Hour, "soon")
		// No DeleteOrganization expectation: gomock fails the test on any call.

		var deleteResp resource.DeleteResponse
		deleteResp.State.Schema = resourceSchema
		r.Delete(ctx, req, &deleteResp)

		if !deleteResp.Diagnostics.HasError() {
			t.Fatalf("expected Delete to reject an unparseable timeout, got no error diagnostics")
		}
	})
}

func TestOrganizationResourceTimeoutsPersistInState(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	ctx := context.Background()
	r := NewOrganizationResource().(*organizationResource)
	clientFactory := mocks.NewMockClientFactory(ctrl)

	var configureResp resource.ConfigureResponse
	r.Configure(ctx, resource.ConfigureRequest{ProviderData: clientFactory}, &configureResp)

	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	resourceSchema := schemaResp.Schema

	org := &langfuse.Organization{ID: "org-123", Name: "Acme Inc"}
	clientFactory.AdminClient.EXPECT().
		CreateOrganization(ctx, &langfuse.CreateOrganizationRequest{Name: "Acme Inc", Metadata: map[string]string{}}).
		Return(org, nil)
	clientFactory.AdminClient.EXPECT().GetOrganization(ctx, "org-123").Return(org, nil)

	var createResp resource.CreateResponse
	createResp.State.Schema = resourceSchema
	r.Create(ctx, resource.CreateRequest{Config: tfsdk.Config{
		Raw: buildObjectValue(map[string]tftypes.Value{
			"id":       tftypes.NewValue(tftypes.String, nil),
			"name":     tftypes.NewValue(tftypes.String, "Acme Inc"),
			"metadata": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, nil),
			"timeouts": organizationTimeoutsValue("45m"),
		}),
		Schema: resourceSchema,
	}}, &createResp)
	if createResp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics from Create: %v", createResp.Diagnostics)
	}

	// Read must keep the block: dropping it would show a diff on every plan.
	var readResp resource.ReadResponse
	readResp.State.Schema = resourceSchema
	r.Read(ctx, resource.ReadRequest{State: createResp.State}, &readResp)
	if readResp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics from Read: %v", readResp.Diagnostics)
	}

	var model organizationResourceModel
	if diags := readResp.State.Get(ctx, &model); diags.HasError() {
		t.Fatalf("unexpected diagnostics reading state: %v", diags)
	}
	got, diags := model.Timeouts.Delete(ctx, time.Second)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics resolving delete timeout: %v", diags)
	}
	if got != 45*time.Minute {
		t.Fatalf("unexpected delete timeout in state. got %s, want 45m0s", got)
	}
}

// organizationTimeoutsTFType is the wire type of the resource's timeouts block.
var organizationTimeoutsTFType = tftypes.Object{
	AttributeTypes: map[string]tftypes.Type{"delete": tftypes.String},
}

// organizationTimeoutsValue builds a timeouts block value. An empty delete means
// the block is absent from the configuration.
func organizationTimeoutsValue(deleteTimeout string) tftypes.Value {
	if deleteTimeout == "" {
		return tftypes.NewValue(organizationTimeoutsTFType, nil)
	}
	return tftypes.NewValue(organizationTimeoutsTFType, map[string]tftypes.Value{
		"delete": tftypes.NewValue(tftypes.String, deleteTimeout),
	})
}

// buildObjectValue builds an organization resource value. Callers that do not
// set "timeouts" get an absent timeouts block.
func buildObjectValue(values map[string]tftypes.Value) tftypes.Value {
	if _, ok := values["timeouts"]; !ok {
		values["timeouts"] = organizationTimeoutsValue("")
	}
	return tftypes.NewValue(
		tftypes.Object{
			AttributeTypes: map[string]tftypes.Type{
				"id":       tftypes.String,
				"name":     tftypes.String,
				"metadata": tftypes.Map{ElementType: tftypes.String},
				"timeouts": organizationTimeoutsTFType,
			},
			OptionalAttributes: map[string]struct{}{"id": {}, "metadata": {}},
		},
		values,
	)
}
