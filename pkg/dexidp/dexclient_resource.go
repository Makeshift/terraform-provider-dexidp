package dexidp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/dexidp/dex/api/v2"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/marcofranssen/terraform-provider-dexidp/pkg/utils"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ resource.Resource                   = &dexClientResoure{}
	_ resource.ResourceWithConfigure      = &dexClientResoure{}
	_ resource.ResourceWithImportState    = &dexClientResoure{}
	_ resource.ResourceWithValidateConfig = &dexClientResoure{}
)

// NewDexClientResource instantiates a new Dex Client resource.
func NewDexClientResource() resource.Resource {
	return &dexClientResoure{}
}

func isUnimplementedError(err error) bool {
	st, ok := status.FromError(err)
	if !ok {
		return strings.Contains(err.Error(), "Unimplemented")
	}
	return st.Code() == codes.Unimplemented
}

type dexClientResoure struct {
	client api.DexClient
}

type dexClientModel struct {
	ID           types.String `tfsdk:"id"`
	ClientID     types.String `tfsdk:"client_id"`
	Secret       types.String `tfsdk:"secret"`
	Name         types.String `tfsdk:"name"`
	Public       types.Bool   `tfsdk:"public"`
	LogoURL      types.String `tfsdk:"logo_url"`
	RedirectURIs types.List   `tfsdk:"redirect_uris"`
	TrustedPeers types.List   `tfsdk:"trusted_peers"`
	// AllowedConnectors is null when the client may use every connector.
	AllowedConnectors types.List   `tfsdk:"allowed_connectors"`
	LastUpdated       types.String `tfsdk:"last_updated"`
}

// Configure adds the provider configured client to the resource.
func (r *dexClientResoure) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	r.client = req.ProviderData.(api.DexClient)
}

// Metadata returns the resource type name.
func (r *dexClientResoure) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_client"
}

// Schema defines the schema for the resource.
func (r *dexClientResoure) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Provision a Dex oauth2 client.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The ID of your terraform resoure (Set to client_id automatically).",
				Computed:    true,
			},
			"last_updated": schema.StringAttribute{
				Description: "Timestamp of the last Terraform update of the Dex client.",
				Computed:    true,
			},
			"client_id": schema.StringAttribute{
				Description: "The ID of your Dex oauth2 client.",
				Required:    true,
			},
			"secret": schema.StringAttribute{
				Description: "The secret of your Dex OAuth2 client. Public clients do not use a secret.",
				Optional:    true,
				Sensitive:   true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"public": schema.BoolAttribute{
				Description: "Whether this is a public client.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.RequiresReplaceIf(
						publicRequiresReplace,
						"Changing whether a client is public requires replacing it.",
						"Changing whether a client is public requires replacing it.",
					),
				},
			},
			"name": schema.StringAttribute{
				Description: "The name of your Dex oauth2 client.",
				Required:    true,
			},
			"logo_url": schema.StringAttribute{
				Description: "The url to the logo of your Dex oauth2 client.",
				Optional:    true,
				Default:     stringdefault.StaticString(""),
				Computed:    true,
			},
			"redirect_uris": schema.ListAttribute{
				Description: "The allowed redirect_uris for this Dex Oauth2 client.",
				ElementType: types.StringType,
				Required:    true,
			},
			"trusted_peers": schema.ListAttribute{
				Description: "The trusted peers for this Dex Oauth2 client.",
				ElementType: types.StringType,
				Optional:    true,
			},
			"allowed_connectors": schema.ListAttribute{
				Description: "The IDs of the connectors this client may log in with. Omit it to allow every connector. " +
					"Requires Dex v2.46 or later; older servers ignore it. Dex cannot clear the list in place, " +
					"so removing it replaces the client.",
				ElementType: types.StringType,
				Optional:    true,
				PlanModifiers: []planmodifier.List{
					listplanmodifier.RequiresReplaceIf(
						allowedConnectorsRequiresReplace,
						"Removing allowed_connectors requires replacing the client.",
						"Removing allowed_connectors requires replacing the client.",
					),
				},
			},
		},
	}
}

// ValidateConfig ensures private clients have a secret and public clients do not
// accidentally send one to Dex.
func (r *dexClientResoure) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config dexClientModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !config.AllowedConnectors.IsNull() && !config.AllowedConnectors.IsUnknown() && len(config.AllowedConnectors.Elements()) == 0 {
		resp.Diagnostics.AddAttributeError(
			path.Root("allowed_connectors"),
			"Empty Allowed Connectors",
			"allowed_connectors must list at least one connector; omit it to allow every connector.",
		)
	}

	if config.Public.IsUnknown() {
		return
	}

	if config.Public.ValueBool() {
		if !config.Secret.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("secret"),
				"Secret Not Allowed",
				"secret must be omitted for a public client.",
			)
		}
		return
	}

	if config.Secret.IsUnknown() {
		return
	}

	if config.Secret.IsNull() || config.Secret.ValueString() == "" {
		resp.Diagnostics.AddAttributeError(
			path.Root("secret"),
			"Secret Required",
			"secret must be configured for a private client.",
		)
	}
}

// Create creates the resource and sets the initial Terraform state.
func (r *dexClientResoure) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dexClientModel
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	redirectURIs := utils.ListStringValuesToSlice(plan.RedirectURIs)
	trustedPeers := utils.ListStringValuesToSlice(plan.TrustedPeers)

	client := &api.Client{
		Id:                plan.ClientID.ValueString(),
		Name:              plan.Name.ValueString(),
		Public:            plan.Public.ValueBool(),
		RedirectUris:      redirectURIs,
		TrustedPeers:      trustedPeers,
		LogoUrl:           plan.LogoURL.ValueString(),
		AllowedConnectors: utils.ListStringValuesToSlice(plan.AllowedConnectors),
	}
	if !plan.Public.ValueBool() {
		client.Secret = plan.Secret.ValueString()
	}

	createClientReq := api.CreateClientReq{Client: client}
	response, err := r.client.CreateClient(ctx, &createClientReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating Dex client",
			fmt.Sprintf("Could not create Dex client, unexpected error: %v", err),
		)
		return
	}
	if response.AlreadyExists {
		resp.Diagnostics.AddError(
			"Error creating Dex client",
			fmt.Sprintf("Could not create Dex client, client with this Name already exists: %v", err),
		)
		return
	}

	plan.ID = types.StringValue(response.Client.GetId())
	plan.LastUpdated = types.StringValue(time.Now().Format(time.RFC850))

	diags = resp.State.Set(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// Read refreshes the Terraform state with the latest data.
func (r *dexClientResoure) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dexClientModel
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	getReq := api.GetClientReq{
		Id: state.ID.ValueString(),
	}
	response, err := r.client.GetClient(ctx, &getReq)
	if err != nil {
		if isUnimplementedError(err) {
			resp.Diagnostics.AddError(
				"Error getting Dex client",
				fmt.Sprintf(
					"The Dex server does not support the GetClient method. "+
						"This usually means you need to upgrade your Dex server to a newer version. "+
						"The GetClient method was added in Dex API v2 (Dex v2.37+). "+
						"Original RPC error: %v",
					err,
				),
			)
		} else {
			resp.Diagnostics.AddError(
				"Error getting Dex client",
				fmt.Sprintf("Could not get Dex client, unexpected error: %v", err),
			)
		}
		return
	}
	c := response.Client

	state.ClientID = state.ID
	state.Name = types.StringValue(c.Name)
	state.LogoURL = types.StringValue(c.LogoUrl)
	state.Public = types.BoolValue(c.Public)
	if c.Public {
		state.Secret = types.StringNull()
	} else {
		state.Secret = types.StringValue(c.Secret)
	}
	// Dex returns an empty list as nil, which ListValueFrom reads as null. redirect_uris is required, so
	// its config is never null; trusted_peers is optional, so it stays null only where state had it null.
	state.RedirectURIs, _ = types.ListValueFrom(ctx, types.StringType, append([]string{}, c.RedirectUris...))
	if len(c.TrustedPeers) == 0 && state.TrustedPeers.IsNull() {
		state.TrustedPeers = types.ListNull(types.StringType)
	} else {
		state.TrustedPeers, _ = types.ListValueFrom(ctx, types.StringType, append([]string{}, c.TrustedPeers...))
	}
	if len(c.AllowedConnectors) == 0 {
		state.AllowedConnectors = types.ListNull(types.StringType)
	} else {
		state.AllowedConnectors, _ = types.ListValueFrom(ctx, types.StringType, c.AllowedConnectors)
	}

	diags = resp.State.Set(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *dexClientResoure) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan dexClientModel
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	redirectURIs := utils.ListStringValuesToSlice(plan.RedirectURIs)
	trustedPeers := utils.ListStringValuesToSlice(plan.TrustedPeers)

	updateClientReq := api.UpdateClientReq{
		Id:                plan.ClientID.ValueString(),
		Name:              plan.Name.ValueString(),
		RedirectUris:      redirectURIs,
		TrustedPeers:      trustedPeers,
		LogoUrl:           plan.LogoURL.ValueString(),
		AllowedConnectors: utils.ListStringValuesToSlice(plan.AllowedConnectors),
	}

	_, err := r.client.UpdateClient(ctx, &updateClientReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Updating Dex Client",
			fmt.Sprintf("Could not update client, unexpected error: %v", err),
		)
		return
	}

	plan.ID = types.StringValue(plan.ClientID.ValueString())
	plan.LastUpdated = types.StringValue(time.Now().Format(time.RFC850))

	diags = resp.State.Set(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *dexClientResoure) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state dexClientModel
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	deleteClientReq := api.DeleteClientReq{
		Id: state.ClientID.ValueString(),
	}

	_, err := r.client.DeleteClient(ctx, &deleteClientReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Deleting Dex Client",
			"Could not delete client, unexpected error: "+err.Error(),
		)
		return
	}
}

// publicRequiresReplace replaces a client only when its public flag really changes. State written by
// releases that did not record the flag holds null for a client Dex stores as confidential, so null
// to false is not a change.
func publicRequiresReplace(_ context.Context, req planmodifier.BoolRequest, resp *boolplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = !req.StateValue.IsNull() || req.PlanValue.ValueBool()
}

// allowedConnectorsRequiresReplace replaces a client only when its connector restriction is removed. Dex's
// UpdateClient treats an empty list as "leave unchanged", so an in-place update could never lift it.
func allowedConnectorsRequiresReplace(_ context.Context, req planmodifier.ListRequest, resp *listplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = len(req.StateValue.Elements()) > 0 && len(req.PlanValue.Elements()) == 0 && !req.PlanValue.IsUnknown()
}

// ImportState imports an existing client into terraform state
func (r *dexClientResoure) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Retrieve import ID and save to id attribute
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
