package provider

import (
	"context"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/langfuse/terraform-provider-langfuse/internal/langfuse"
)

var _ resource.Resource = &organizationResource{}
var _ resource.ResourceWithImportState = &organizationResource{}

// Langfuse deletes an organization's projects asynchronously, so an organization
// delete issued right after its projects are removed can transiently fail until
// that background cleanup completes. Delete polls with these defaults.
//
// With default worker settings Langfuse purges one project every 10 minutes
// instance-wide, so the default covers an organization with a few projects.
// Larger organizations set the delete timeout in the resource's timeouts block.
const (
	defaultOrganizationDeleteTimeout      = 30 * time.Minute
	defaultOrganizationDeletePollInterval = 5 * time.Second
)

// The API answers both "projects still active" and "projects soft-deleted but not
// yet cleaned up" with the same error; only the message tells them apart, and only
// the latter resolves by waiting.
const (
	organizationHasProjectsError         = "Cannot delete organization with existing projects"
	organizationProjectsPendingDeleteMsg = "Deletion of your projects is still being processed"
)

func NewOrganizationResource() resource.Resource {
	return &organizationResource{
		deleteTimeout:      defaultOrganizationDeleteTimeout,
		deletePollInterval: defaultOrganizationDeletePollInterval,
	}
}

type organizationResourceModel struct {
	ID       types.String   `tfsdk:"id"`
	Name     types.String   `tfsdk:"name"`
	Metadata types.Map      `tfsdk:"metadata"`
	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

// organizationTimeoutsOpts declares which operations take a configurable timeout.
// Only delete waits on anything: the other operations are single API calls.
func organizationTimeoutsOpts() timeouts.Opts {
	return timeouts.Opts{
		Delete: true,
		DeleteDescription: "How long to wait for Langfuse to finish purging the organization's deleted projects " +
			"so the organization can be removed, as a duration string such as \"45m\" or \"2h\". " +
			"Defaults to 30 minutes. With default worker settings " +
			"Langfuse purges one project every 10 minutes, so allow about 10 minutes per project.",
	}
}

// nullOrganizationTimeouts is the timeouts value of an organization that has no
// timeouts block, for example one that was just imported.
func nullOrganizationTimeouts() timeouts.Value {
	return timeouts.Value{
		Object: types.ObjectNull(map[string]attr.Type{"delete": types.StringType}),
	}
}

type organizationResource struct {
	AdminClient langfuse.AdminClient

	deleteTimeout      time.Duration
	deletePollInterval time.Duration
}

func (r *organizationResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	r.AdminClient = req.ProviderData.(langfuse.ClientFactory).NewAdminClient()
}

func (r *organizationResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization"
}

func (r *organizationResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Langfuse organization through the Instance Management API. Requires admin_api_key on the provider and a self-hosted Langfuse instance; not available on Langfuse Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The display name of the organization.",
			},
			"metadata": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Metadata for the organization as key-value pairs.",
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, organizationTimeoutsOpts()),
		},
	}
}

func (r *organizationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data organizationResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	metadata := make(map[string]string)
	if !data.Metadata.IsNull() && !data.Metadata.IsUnknown() {
		resp.Diagnostics.Append(data.Metadata.ElementsAs(ctx, &metadata, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	org, err := r.AdminClient.CreateOrganization(ctx, &langfuse.CreateOrganizationRequest{
		Name:     data.Name.ValueString(),
		Metadata: metadata,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating organization", err.Error())
		return
	}

	var metadataMap types.Map
	if len(org.Metadata) > 0 {
		var diags diag.Diagnostics
		metadataMap, diags = types.MapValueFrom(ctx, types.StringType, org.Metadata)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
	} else {
		metadataMap = types.MapNull(types.StringType)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &organizationResourceModel{
		ID:       types.StringValue(org.ID),
		Name:     types.StringValue(org.Name),
		Metadata: metadataMap,
		Timeouts: data.Timeouts,
	})...)
}

func (r *organizationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data organizationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if r.AdminClient == nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
		return
	}

	org, err := r.AdminClient.GetOrganization(ctx, data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading organization", err.Error())
		return
	}

	var metadataMap types.Map
	if len(org.Metadata) > 0 {
		var diags diag.Diagnostics
		metadataMap, diags = types.MapValueFrom(ctx, types.StringType, org.Metadata)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
	} else {
		metadataMap = types.MapNull(types.StringType)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &organizationResourceModel{
		ID:       types.StringValue(org.ID),
		Name:     types.StringValue(org.Name),
		Metadata: metadataMap,
		Timeouts: data.Timeouts,
	})...)
}

func (r *organizationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data organizationResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Get ID from current state (ID is not in config during updates)
	var currentState organizationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &currentState)...)
	if resp.Diagnostics.HasError() {
		return
	}

	orgID := currentState.ID.ValueString()

	metadata := make(map[string]string)
	if !data.Metadata.IsNull() && !data.Metadata.IsUnknown() {
		resp.Diagnostics.Append(data.Metadata.ElementsAs(ctx, &metadata, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	request := &langfuse.UpdateOrganizationRequest{
		Name:     data.Name.ValueString(),
		Metadata: metadata,
	}

	org, err := r.AdminClient.UpdateOrganization(ctx, orgID, request)
	if err != nil {
		resp.Diagnostics.AddError("Error updating organization", err.Error())
		return
	}

	var metadataMap types.Map
	if len(org.Metadata) > 0 {
		var diags diag.Diagnostics
		metadataMap, diags = types.MapValueFrom(ctx, types.StringType, org.Metadata)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
	} else {
		metadataMap = types.MapNull(types.StringType)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &organizationResourceModel{
		ID:       types.StringValue(org.ID),
		Name:     types.StringValue(org.Name),
		Metadata: metadataMap,
		Timeouts: data.Timeouts,
	})...)
}

func (r *organizationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data organizationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Langfuse removes an organization's projects asynchronously, so the delete can
	// transiently fail while that background cleanup is still in flight. Poll-retry
	// until it succeeds instead of swallowing the error and dropping the resource from
	// state, which would leave the organization orphaned in a persistent
	// (non-ephemeral) Langfuse instance.
	//
	// The wait is bounded by the delete timeout from the resource's timeouts block,
	// falling back to the resource default when the block is absent.
	deleteTimeout, diags := data.Timeouts.Delete(ctx, r.deleteTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	orgID := data.ID.ValueString()
	started := time.Now()
	deadline := started.Add(deleteTimeout)
	waiting := false
	for {
		err := r.AdminClient.DeleteOrganization(ctx, orgID)
		if err == nil || langfuse.IsNotFound(err) {
			// Deleted, or already gone; the framework removes the resource from state.
			return
		}

		if !strings.Contains(err.Error(), organizationHasProjectsError) ||
			!strings.Contains(err.Error(), organizationProjectsPendingDeleteMsg) {
			resp.Diagnostics.AddError("Error deleting organization", err.Error())
			return
		}

		if time.Now().After(deadline) {
			resp.Diagnostics.AddError(
				"Error deleting organization",
				"timed out after "+deleteTimeout.String()+" waiting for the organization's "+
					"projects to finish deleting so the organization could be removed. "+
					"The organization is still in state, so applying again retries the delete. "+
					"To wait longer, set delete in the resource's timeouts block. Last error: "+err.Error(),
			)
			return
		}

		if !waiting {
			waiting = true
			tflog.Info(ctx, "Waiting for Langfuse to purge the organization's deleted projects", map[string]any{
				"id":      orgID,
				"timeout": deleteTimeout.String(),
			})
		} else {
			tflog.Debug(ctx, "Organization's deleted projects are still being purged", map[string]any{
				"id":      orgID,
				"elapsed": time.Since(started).Round(time.Second).String(),
			})
		}

		select {
		case <-ctx.Done():
			resp.Diagnostics.AddError("Error deleting organization", ctx.Err().Error())
			return
		case <-time.After(r.deletePollInterval):
		}
	}
}

func (r *organizationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import by organization ID
	orgID := req.ID

	// Use the GetOrganization API to fetch the organization details
	org, err := r.AdminClient.GetOrganization(ctx, orgID)
	if err != nil {
		resp.Diagnostics.AddError("Error importing organization",
			"Could not read organization "+orgID+": "+err.Error())
		return
	}

	// Convert metadata to the appropriate type
	var metadataMap types.Map
	if len(org.Metadata) > 0 {
		var diags diag.Diagnostics
		metadataMap, diags = types.MapValueFrom(ctx, types.StringType, org.Metadata)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
	} else {
		metadataMap = types.MapNull(types.StringType)
	}

	// Set the imported state
	resp.Diagnostics.Append(resp.State.Set(ctx, &organizationResourceModel{
		ID:       types.StringValue(org.ID),
		Name:     types.StringValue(org.Name),
		Metadata: metadataMap,
		Timeouts: nullOrganizationTimeouts(),
	})...)

	// Set the ID attribute explicitly (this is a best practice for import)
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
