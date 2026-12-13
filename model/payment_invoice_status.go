package model

import "github.com/QuantumNous/new-api/common"

// FillPaymentInvoiceStatuses 只补充已授权当前页的成功订单。空串表示查无申请，nil 表示未查到状态信息。
func FillPaymentInvoiceStatuses(records []*PaymentRecord) error {
	type orderKey struct {
		userID    int
		orderType string
		orderID   int
	}
	orders := make(map[orderKey]*PaymentRecord, len(records))
	ids := make([]int, 0, len(records))
	users := make([]int, 0, len(records))
	for _, record := range records {
		if record == nil || record.Status != common.TopUpStatusSuccess || record.Id <= 0 || record.UserId <= 0 {
			continue
		}
		orders[orderKey{record.UserId, record.OrderType, record.Id}] = record
		ids = append(ids, record.Id)
		users = append(users, record.UserId)
	}
	if len(ids) == 0 {
		return nil
	}
	var rows []struct {
		UserId    int
		OrderType string
		OrderId   int
		Status    string
	}
	err := DB.Table("invoice_request_items AS i").
		Select("i.user_id, i.order_type, i.order_id, r.status").
		Joins("JOIN invoice_requests AS r ON r.id = i.invoice_request_id AND r.user_id = i.user_id").
		Where("i.order_id IN ? AND i.user_id IN ? AND i.source_type <> ?", ids, users, InvoiceSourceTypeManualTransfer).
		Scan(&rows).Error
	if err != nil {
		return err
	}
	for _, record := range orders {
		record.InvoiceStatus = new(string)
	}
	// 驳回后可以重新申请，历史驳回不应覆盖当前申请或已开票状态。
	priority := map[string]int{InvoiceStatusInvoiced: 3, InvoiceStatusPending: 2, InvoiceStatusRejected: 1}
	for _, row := range rows {
		record := orders[orderKey{row.UserId, row.OrderType, row.OrderId}]
		if record != nil && priority[row.Status] > priority[*record.InvoiceStatus] {
			*record.InvoiceStatus = row.Status
		}
	}
	return nil
}
