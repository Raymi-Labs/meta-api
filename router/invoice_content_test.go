package router

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/require"
)

func TestInvoiceContentStatusOptionAndCreateRoutes(t *testing.T) {
	api := setupTicketAPI(t)
	require.NoError(t, model.DB.AutoMigrate(&model.TopUp{}, &model.InvoiceRequest{}, &model.InvoiceRequestItem{}, &model.InvoiceRequestProductItem{}))
	const key = operation_setting.InvoiceContentOptionsKey
	oldOptions, oldContent, oldFee := common.OptionMap, operation_setting.GetInvoiceContentOptionsText(), common.InvoiceServiceFeeRate
	t.Cleanup(func() {
		common.OptionMap, common.InvoiceServiceFeeRate = oldOptions, oldFee
		operation_setting.LoadInvoiceContentOptionsFromDB(oldContent)
	})
	common.OptionMap = map[string]string{key: operation_setting.LoadInvoiceContentOptionsFromDB("")}
	common.InvoiceServiceFeeRate = 0
	owner := api.user("content-owner", common.UserStatusEnabled)
	root := api.user("content-root", common.UserStatusEnabled)
	require.NoError(t, model.DB.Model(root).Update("role", common.RoleRootUser).Error)
	statusOptions := func() any {
		t.Helper()
		res := api.ok(0, 0, http.MethodGet, "/api/status", nil)
		require.Equal(t, http.StatusOK, res.Code)
		return res.object()["invoice_content_options"]
	}
	defaults := operation_setting.DefaultInvoiceContentOptions()
	require.Equal(t, []any{defaults[0], defaults[1], defaults[2]}, statusOptions())
	const path = "/api/option/"
	body := map[string]any{"key": key, "value": " 类目乙\r\n类目甲\r类目乙 "}
	api.denied(owner.Id, common.RoleCommonUser, http.MethodPut, path, body)
	require.Equal(t, http.StatusOK, api.ok(root.Id, common.RoleRootUser, http.MethodPut, path, body).Code)
	require.Equal(t, []any{"类目乙", "类目甲"}, statusOptions())

	for _, tc := range []struct {
		value   any
		message string
	}{
		{" \r\n", "开票类目至少需要保留 1 项"},
		{"类\t目", "开票类目不能包含控制字符"},
		{nil, "开票类目配置必须是文本"},
		{[]string{"其他类目"}, "开票类目配置必须是文本"},
	} {
		body["value"] = tc.value
		resp := api.call(root.Id, common.RoleRootUser, http.MethodPut, path, body)
		require.Equal(t, http.StatusOK, resp.Code)
		require.False(t, resp.Success)
		require.Equal(t, tc.message, resp.Message)
	}
	var option model.Option
	require.NoError(t, model.DB.First(&option, model.Option{Key: key}).Error)
	require.Equal(t, "类目乙\n类目甲", option.Value)
	require.Equal(t, option.Value, common.OptionMap[key])
	require.Equal(t, []any{"类目乙", "类目甲"}, statusOptions())

	order := model.TopUp{
		UserId: owner.Id, TradeNo: "INVOICE-CONTENT-HTTP", Status: common.TopUpStatusSuccess,
		Amount: 100, Money: 50, PaidMoney: 50, PaidCurrency: "CNY", PaymentMethod: "alipay",
	}
	require.NoError(t, order.Insert())
	const invoicePath = "/api/user/invoices"
	form := map[string]any{
		"title": "测试抬头", "email": "invoice@example.com", "remark": "原备注",
		"orders": []model.InvoiceOrderRef{{Id: order.Id, OrderType: model.PaymentRecordTypeTopUp}},
	}
	resp := api.call(owner.Id, common.RoleCommonUser, http.MethodPost, invoicePath, form)
	require.Equal(t, http.StatusOK, resp.Code)
	require.False(t, resp.Success)
	require.Equal(t, "请选择开票类目", resp.Message)
	form["invoice_content"] = defaults[0]
	resp = api.call(owner.Id, common.RoleCommonUser, http.MethodPost, invoicePath, form)
	require.False(t, resp.Success)
	require.Equal(t, "所选开票类目无效或已停用，请刷新后重新选择", resp.Message)
	form["invoice_content"] = " 类目甲 "
	resp = api.ok(owner.Id, common.RoleCommonUser, http.MethodPost, invoicePath, form)
	require.Equal(t, http.StatusOK, resp.Code)
	require.Equal(t, "类目甲", resp.object()["invoice_content"])
	require.Equal(t, "原备注", resp.object()["remark"])
	var saved model.InvoiceRequest
	require.NoError(t, model.DB.Where("user_id = ?", owner.Id).First(&saved).Error)
	require.Equal(t, "类目甲", saved.InvoiceContent)
	require.Equal(t, "原备注", saved.Remark)
}
