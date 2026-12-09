package router

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestInvoicePaymentRefsRouteRequiresAdmin(t *testing.T) {
	api := setupTicketAPI(t)
	require.NoError(t, model.DB.AutoMigrate(&model.InvoiceRequest{}, &model.InvoiceRequestItem{}, &model.InvoiceRequestProductItem{}))
	owner := api.user("invoice-owner", common.UserStatusEnabled)
	admin := api.user("invoice-admin", common.UserStatusEnabled)
	invoice := model.InvoiceRequest{UserId: owner.Id, SourceType: model.InvoiceSourceTypeManualTransfer}
	require.NoError(t, model.DB.Create(&invoice).Error)
	path := fmt.Sprintf("/api/user/invoices/%d/sync-payment-refs", invoice.Id)
	require.Equal(t, http.StatusUnauthorized, api.call(0, 0, http.MethodPost, path, nil).Code)
	require.Equal(t, http.StatusForbidden, api.call(owner.Id, common.RoleCommonUser, http.MethodPost, path, nil).Code)
	result := api.ok(admin.Id, common.RoleAdminUser, http.MethodPost, path, nil)
	require.EqualValues(t, 0, result.object()["synced"])
}
