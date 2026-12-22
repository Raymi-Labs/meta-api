/*
Copyright (C) 2025 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

import React from 'react';
import { BillingListState } from './BillingRecords';
import {
  Button,
  Card,
  Checkbox,
  DatePicker,
  Input,
  Modal,
  Select,
  Space,
  Table,
  Tag,
  TextArea,
  Typography,
} from '@douyinfe/semi-ui';
import { renderQuota, timestamp2string } from '../../../../helpers';
import { formatPaymentRecordMoney as formatMoney } from '../../../../helpers/paymentRecordView';
import { MAX_MANUAL_INVOICE_ROWS } from './historyConfig';
import { MAX_TICKET_SCENARIO_RUNES } from './invoiceContentHelper';

export default function InvoiceApplyModal({
  t,
  renderRecordNo,
  renderRecordType,
  isSellableTokenPurchase,
  invoiceApplyVisible,
  submitInvoiceRequest,
  closeInvoiceApplyModal,
  invoiceSubmitting,
  invoiceAmountBelowMinimum,
  isMobile,
  invoiceForm,
  handleInvoiceSourceChange,
  handleInvoiceFormChange,
  handleInvoiceContentSelect,
  removeManualInvoiceTransaction,
  updateManualInvoiceTransaction,
  addManualInvoiceTransaction,
  selectedInvoiceOrders,
  invoiceApplySummary,
  estimatedInvoiceFeeQuota,
  invoiceFeeInsufficient,
  userWalletQuota,
  eligibleInvoiceOrders,
  eligibleInvoiceLoading,
  eligibleInvoiceError,
  retryEligibleOrders,
  getInvoiceOrderKey,
  selectedInvoiceOrderKeys,
  setSelectedInvoiceOrderKeys,
  buildTableEmpty,
  invoiceContentOptions = [],
  invoiceContentInvalidated = false,
  categoryTicketVisible = false,
  categoryTicketSubmitting = false,
  categoryTicketError = '',
  categoryTicketForm = { desiredCategory: '', scenarioDescription: '' },
  createdCategoryTicket = null,
  openCategoryTicketModal,
  closeCategoryTicketModal,
  handleCategoryTicketFieldChange,
  submitCategoryTicket,
}) {
  const { Text } = Typography;
  const renderOrderAmount = (record) => (
    <Text type='danger'>
      {isSellableTokenPurchase(record)
        ? renderQuota(record?.amount || 0)
        : formatMoney(record?.money)}
    </Text>
  );
  const invoiceOrderColumns = [
    {
      title: t('订单号'),
      dataIndex: 'trade_no',
      key: 'trade_no',
      width: 220,
      render: (_, record) => renderRecordNo(record),
    },
    {
      title: t('类型 / 商品'),
      key: 'record_type',
      render: (_, record) => renderRecordType(record),
    },
    {
      title: t('支付金额'),
      key: 'money',
      width: 140,
      render: (_, record) => renderOrderAmount(record),
    },
    {
      title: t('支付时间'),
      dataIndex: 'complete_time',
      key: 'complete_time',
      width: 160,
      render: (value) => (value ? timestamp2string(value) : '-'),
    },
  ];
  // 保留 Semi 的单选、全选与键盘支持，手机把同笔订单折进一列。
  const mobileOrderColumn = {
    key: 'order',
    title: t('订单'),
    render: (_, record) => (
      <div className='invoice-order-mobile'>
        <div>
          {renderRecordType(record)}
          {renderOrderAmount(record)}
        </div>
        {renderRecordNo(record)}
        {record.complete_time ? (
          <Text type='tertiary' size='small'>
            {timestamp2string(record.complete_time)}
          </Text>
        ) : null}
      </div>
    ),
  };

  return (
    <>
      <Modal
        className='topup-history-modal wallet-bill-apply'
        title={t('申请发票')}
        visible={invoiceApplyVisible}
        onOk={submitInvoiceRequest}
        onCancel={closeInvoiceApplyModal}
        confirmLoading={invoiceSubmitting}
        cancelButtonProps={{ autoFocus: !isMobile }}
        okButtonProps={{ disabled: invoiceAmountBelowMinimum }}
        closeOnEsc={!categoryTicketVisible && !invoiceSubmitting}
        maskClosable={false}
        size={isMobile ? 'full-width' : 'large'}
        style={isMobile ? undefined : { width: '1000px', maxWidth: '95vw' }}
      >
        <div className='space-y-4'>
          <Card
            bordered={false}
            bodyStyle={{ padding: 12 }}
            style={{
              background: 'var(--semi-color-fill-0)',
              border: '1px solid var(--semi-color-border)',
            }}
          >
            <div className='text-xs mb-1'>{t('付款凭证来源')}</div>
            <Select
              value={invoiceForm.sourceType}
              optionList={[
                { label: t('平台订单'), value: 'system_order' },
                { label: t('转账'), value: 'manual_transfer' },
              ]}
              onChange={handleInvoiceSourceChange}
              style={{ width: '100%' }}
            />
            <div className='mt-2'>
              <Text type='tertiary' size='small'>
                {t(
                  invoiceForm.sourceType === 'manual_transfer'
                    ? '人工转账仅作为开票凭证，不会自动增加或扣减钱包余额，提交后需管理员核验。'
                    : '平台订单信息将自动复制为不可变的开票快照。',
                )}
              </Text>
            </div>
          </Card>

          <div
            className='grid gap-3'
            style={{
              gridTemplateColumns: isMobile
                ? '1fr'
                : 'repeat(2, minmax(0, 1fr))',
            }}
          >
            <div>
              <div className='text-xs mb-1'>{t('发票类型')}</div>
              <Select
                value={invoiceForm.invoiceType}
                optionList={[
                  { label: t('普票'), value: 'normal' },
                  { label: t('专票'), value: 'special' },
                ]}
                onChange={(value) =>
                  handleInvoiceFormChange('invoiceType', value)
                }
                style={{ width: '100%' }}
              />
            </div>
            <div>
              <div className='text-xs mb-1'>{t('抬头类型')}</div>
              <Select
                value={invoiceForm.titleType}
                disabled={invoiceForm.invoiceType === 'special'}
                optionList={[
                  { label: t('企业'), value: 'company' },
                  { label: t('个人'), value: 'personal' },
                ]}
                onChange={(value) =>
                  handleInvoiceFormChange('titleType', value)
                }
                style={{ width: '100%' }}
              />
            </div>
            <div
              style={{
                gridColumn: isMobile ? undefined : '1 / -1',
              }}
            >
              <div className='text-xs mb-1'>{t('开票类目')}</div>
              <Select
                key={invoiceContentInvalidated ? 'invalidated' : 'active'}
                data-testid='invoice-content-select'
                value={invoiceForm.invoiceContent || undefined}
                placeholder={t('请选择开票类目')}
                validateStatus={
                  invoiceContentInvalidated ? 'warning' : 'default'
                }
                optionList={invoiceContentOptions.map((item) => ({
                  label: item,
                  value: item,
                }))}
                onSelect={(value) => {
                  if (typeof handleInvoiceContentSelect === 'function') {
                    handleInvoiceContentSelect(value);
                  } else {
                    handleInvoiceFormChange('invoiceContent', value);
                  }
                }}
                onChange={(value) =>
                  handleInvoiceFormChange('invoiceContent', value)
                }
                style={{ width: '100%' }}
              />
              {invoiceContentInvalidated ? (
                <div
                  data-testid='invoice-content-invalidated-banner'
                  role='alert'
                  className='mt-1.5 rounded-lg px-3 py-2 text-xs'
                  style={{
                    background: 'var(--semi-color-warning-light-default)',
                    border: '1px solid var(--semi-color-warning)',
                  }}
                >
                  <Text type='warning' size='small'>
                    {t('原选开票类目已停用，请重新选择开票类目')}
                  </Text>
                </div>
              ) : null}
              <div className='mt-1.5 flex flex-wrap items-center justify-between gap-2'>
                <Text type='tertiary' size='small'>
                  {t('仅支持列表内合规类目，没有您需要的类目？')}
                </Text>
                <Button
                  size='default'
                  theme='light'
                  type='primary'
                  style={{ minHeight: 34, height: 'auto', paddingBlock: 6 }}
                  onClick={openCategoryTicketModal}
                >
                  {t('提交新增类目申请')}
                </Button>
              </div>
              {createdCategoryTicket ? (
                <div
                  data-testid='category-ticket-created-banner'
                  className='mt-2 rounded-lg px-3 py-2 flex flex-wrap items-center justify-between gap-2 text-xs'
                  style={{
                    background: 'var(--semi-color-success-light-default)',
                    border: '1px solid var(--semi-color-success)',
                  }}
                >
                  <Text size='small'>
                    {t(
                      '已提交新增类目申请（{{category}}），工单 #{{id}} 审核通过后即可选用。',
                      {
                        category: createdCategoryTicket.categoryName,
                        id: createdCategoryTicket.id,
                      },
                    )}
                  </Text>
                  <a
                    href={`/console/tickets?id=${encodeURIComponent(createdCategoryTicket.id ?? '')}`}
                    target='_blank'
                    rel='noopener noreferrer'
                    className='font-medium underline'
                    style={{ color: 'var(--semi-color-primary)' }}
                  >
                    {t('查看工单进度')}
                  </a>
                </div>
              ) : null}
            </div>
            <div>
              <div className='text-xs mb-1'>
                {t(
                  invoiceForm.invoiceType === 'special'
                    ? '单位名称'
                    : '发票抬头',
                )}
              </div>
              <Input
                value={invoiceForm.title}
                onChange={(value) => handleInvoiceFormChange('title', value)}
                placeholder={t(
                  invoiceForm.invoiceType === 'special'
                    ? '请输入单位名称'
                    : '请输入发票抬头',
                )}
                maxLength={128}
                showClear
              />
            </div>
            <div>
              <div className='text-xs mb-1'>{t('税号')}</div>
              <Input
                value={invoiceForm.taxNumber}
                onChange={(value) =>
                  handleInvoiceFormChange('taxNumber', value)
                }
                placeholder={t(
                  invoiceForm.invoiceType === 'special'
                    ? '专票必填'
                    : '企业抬头必填',
                )}
                maxLength={64}
                showClear
              />
            </div>
            {invoiceForm.invoiceType === 'special' ? (
              <>
                <div>
                  <div className='text-xs mb-1'>{t('注册地址')}</div>
                  <Input
                    value={invoiceForm.registeredAddress}
                    onChange={(value) =>
                      handleInvoiceFormChange('registeredAddress', value)
                    }
                    placeholder={t('可选')}
                    maxLength={255}
                    showClear
                  />
                </div>
                <div>
                  <div className='text-xs mb-1'>{t('注册电话')}</div>
                  <Input
                    value={invoiceForm.registeredPhone}
                    onChange={(value) =>
                      handleInvoiceFormChange('registeredPhone', value)
                    }
                    placeholder={t('可选')}
                    maxLength={64}
                    showClear
                  />
                </div>
                <div>
                  <div className='text-xs mb-1'>{t('开户银行')}</div>
                  <Input
                    value={invoiceForm.bankName}
                    onChange={(value) =>
                      handleInvoiceFormChange('bankName', value)
                    }
                    placeholder={t('可选')}
                    maxLength={128}
                    showClear
                  />
                </div>
                <div>
                  <div className='text-xs mb-1'>{t('银行账号')}</div>
                  <Input
                    value={invoiceForm.bankAccount}
                    onChange={(value) =>
                      handleInvoiceFormChange('bankAccount', value)
                    }
                    placeholder={t('可选')}
                    maxLength={128}
                    showClear
                  />
                </div>
              </>
            ) : null}
            <div>
              <div className='text-xs mb-1'>{t('接收邮箱')}</div>
              <Input
                value={invoiceForm.email}
                onChange={(value) => handleInvoiceFormChange('email', value)}
                placeholder={t('用于接收电子发票')}
                maxLength={128}
                showClear
              />
            </div>
            <div>
              <div className='text-xs mb-1'>{t('手机号')}</div>
              <Input
                value={invoiceForm.phone}
                onChange={(value) => handleInvoiceFormChange('phone', value)}
                placeholder={t('可选')}
                maxLength={32}
                showClear
              />
            </div>
            <div>
              <div className='text-xs mb-1'>{t('备注')}</div>
              <Input
                value={invoiceForm.remark}
                onChange={(value) => handleInvoiceFormChange('remark', value)}
                placeholder={t('可选')}
                maxLength={1000}
                showClear
              />
            </div>
          </div>

          <Card
            bordered={false}
            bodyStyle={{ padding: 12 }}
            style={{
              background: 'var(--semi-color-fill-0)',
              border: '1px solid var(--semi-color-border)',
            }}
          >
            <div className='flex flex-col gap-2'>
              <Checkbox
                checked={invoiceForm.needDetailBill}
                disabled={invoiceForm.sourceType === 'manual_transfer'}
                onChange={(event) =>
                  handleInvoiceFormChange(
                    'needDetailBill',
                    event.target.checked,
                  )
                }
              >
                {t('同时申请明细账单')}
              </Checkbox>
              <Checkbox
                checked={invoiceForm.needServiceConfirmation}
                disabled={invoiceForm.sourceType === 'manual_transfer'}
                onChange={(event) =>
                  handleInvoiceFormChange(
                    'needServiceConfirmation',
                    event.target.checked,
                  )
                }
              >
                {t('同时申请产品明细清单')}
              </Checkbox>
            </div>
            <div className='mt-1'>
              <Text type='tertiary' size='small'>
                {t('审核通过后可按申请选项随发票邮件一并发送。')}
              </Text>
            </div>
          </Card>

          {invoiceForm.sourceType === 'manual_transfer' ? (
            <>
              <Card
                title={t('银行转账明细')}
                bordered={false}
                bodyStyle={{ padding: 12 }}
                style={{ border: '1px solid var(--semi-color-border)' }}
              >
                <div className='space-y-3'>
                  {invoiceForm.manualTransactions.map((item, index) => (
                    <div
                      key={item.key}
                      className='rounded-lg p-3'
                      style={{
                        background: 'var(--semi-color-fill-0)',
                        border: '1px solid var(--semi-color-border)',
                      }}
                    >
                      <div className='mb-3 flex items-center justify-between gap-2'>
                        <Text strong>
                          {t('转账记录')} #{index + 1}
                        </Text>
                        <Button
                          size='small'
                          type='danger'
                          theme='borderless'
                          disabled={invoiceForm.manualTransactions.length <= 1}
                          onClick={() =>
                            removeManualInvoiceTransaction(item.key)
                          }
                        >
                          {t('删除')}
                        </Button>
                      </div>
                      <div
                        className='grid gap-3'
                        style={{
                          gridTemplateColumns: isMobile
                            ? '1fr'
                            : 'repeat(2, minmax(0, 1fr))',
                        }}
                      >
                        <div>
                          <div className='text-xs mb-1'>{t('银行流水号')}</div>
                          <Input
                            value={item.tradeNo}
                            onChange={(value) =>
                              updateManualInvoiceTransaction(
                                item.key,
                                'tradeNo',
                                value,
                              )
                            }
                            maxLength={255}
                            showClear
                          />
                        </div>
                        <div>
                          <div className='text-xs mb-1'>{t('转账时间')}</div>
                          <DatePicker
                            type='dateTime'
                            value={item.paidAt}
                            onChange={(value) =>
                              updateManualInvoiceTransaction(
                                item.key,
                                'paidAt',
                                value,
                              )
                            }
                            disabledDate={(date) =>
                              date instanceof Date &&
                              date.getTime() > Date.now()
                            }
                            style={{ width: '100%' }}
                          />
                        </div>
                        <div>
                          <div className='text-xs mb-1'>{t('付款方名称')}</div>
                          <Input
                            value={item.payerName}
                            onChange={(value) =>
                              updateManualInvoiceTransaction(
                                item.key,
                                'payerName',
                                value,
                              )
                            }
                            maxLength={128}
                            showClear
                          />
                        </div>
                        <div>
                          <div className='text-xs mb-1'>{t('收款方名称')}</div>
                          <Input
                            value={item.payeeName}
                            disabled
                            maxLength={128}
                          />
                        </div>
                        <div>
                          <div className='text-xs mb-1'>{t('付款银行')}</div>
                          <Input
                            value={item.transferBankName}
                            onChange={(value) =>
                              updateManualInvoiceTransaction(
                                item.key,
                                'transferBankName',
                                value,
                              )
                            }
                            maxLength={128}
                            showClear
                          />
                        </div>
                        <div>
                          <div className='text-xs mb-1'>{t('转账金额')}</div>
                          <Input
                            type='number'
                            value={item.money}
                            onChange={(value) =>
                              updateManualInvoiceTransaction(
                                item.key,
                                'money',
                                value,
                              )
                            }
                            prefix='¥'
                          />
                        </div>
                        <div
                          style={{
                            gridColumn: isMobile ? undefined : '1 / -1',
                          }}
                        >
                          <div className='text-xs mb-1'>{t('转账备注')}</div>
                          <Input
                            value={item.remark}
                            onChange={(value) =>
                              updateManualInvoiceTransaction(
                                item.key,
                                'remark',
                                value,
                              )
                            }
                            maxLength={500}
                            showClear
                          />
                        </div>
                      </div>
                    </div>
                  ))}
                  <Button
                    theme='outline'
                    disabled={
                      invoiceForm.manualTransactions.length >=
                      MAX_MANUAL_INVOICE_ROWS
                    }
                    onClick={addManualInvoiceTransaction}
                  >
                    {t('新增转账记录')}
                  </Button>
                </div>
              </Card>

              <Card
                title={t('产品明细清单')}
                bordered={false}
                bodyStyle={{ padding: 12 }}
                style={{ border: '1px solid var(--semi-color-border)' }}
              >
                <Text type='tertiary'>
                  {t(
                    '系统将自动生成一条“AI API 调用服务”产品明细，数量为 1 项，单价和金额取转账总额；不会自动生成或增加钱包额度。',
                  )}
                </Text>
              </Card>
            </>
          ) : null}

          <Card
            bordered={false}
            bodyStyle={{ padding: 12 }}
            style={{
              background: 'var(--semi-color-fill-0)',
              border: '1px solid var(--semi-color-border)',
            }}
          >
            <Space wrap>
              <Text strong>
                {invoiceForm.sourceType === 'manual_transfer'
                  ? `${t('已录入')} ${invoiceForm.manualTransactions.length} ${t('笔转账')}`
                  : `${t('已选')} ${selectedInvoiceOrders.length} ${t('笔订单')}`}
              </Text>
              <Text type='danger'>
                {t('金额')} {formatMoney(invoiceApplySummary.money)}
              </Text>
              <Text type={invoiceAmountBelowMinimum ? 'danger' : 'tertiary'}>
                {t('每次发票申请金额合计最低为人民币 20 元')}
              </Text>
              {invoiceApplySummary.quota > 0 ? (
                <Text type='tertiary'>
                  {t('额度')} {renderQuota(invoiceApplySummary.quota)}
                </Text>
              ) : null}
              {estimatedInvoiceFeeQuota > 0 ? (
                <Text type={invoiceFeeInsufficient ? 'danger' : 'warning'}>
                  {t('预计手续费')} {renderQuota(estimatedInvoiceFeeQuota)}
                </Text>
              ) : null}
              {invoiceFeeInsufficient ? (
                <Text type='danger'>
                  {t('余额不足，无法支付发票手续费')}（{t('当前余额')}{' '}
                  {renderQuota(userWalletQuota)}）
                </Text>
              ) : null}
            </Space>
          </Card>

          {invoiceForm.sourceType === 'system_order' ? (
            eligibleInvoiceLoading || eligibleInvoiceError ? (
              <BillingListState
                t={t}
                failed={eligibleInvoiceError}
                errorMessage={t('加载可开票订单失败')}
                onRetry={retryEligibleOrders}
              />
            ) : (
              <Table
                columns={isMobile ? [mobileOrderColumn] : invoiceOrderColumns}
                dataSource={eligibleInvoiceOrders}
                rowKey={(record) => getInvoiceOrderKey(record)}
                size='small'
                pagination={false}
                scroll={isMobile ? undefined : { x: '100%' }}
                rowSelection={{
                  selectedRowKeys: selectedInvoiceOrderKeys,
                  onChange: (keys) => setSelectedInvoiceOrderKeys(keys),
                }}
                empty={buildTableEmpty(t, '暂无可开票订单')}
              />
            )
          ) : null}
        </div>
      </Modal>

      <Modal
        className='topup-history-modal invoice-category-ticket-modal'
        title={t('申请新增开票类目')}
        visible={categoryTicketVisible}
        onOk={submitCategoryTicket}
        onCancel={closeCategoryTicketModal}
        okText={t('提交申请')}
        cancelText={t('取消')}
        confirmLoading={categoryTicketSubmitting}
        cancelButtonProps={{ disabled: categoryTicketSubmitting }}
        closable={!categoryTicketSubmitting}
        closeOnEsc={!categoryTicketSubmitting}
        maskClosable={false}
        size={isMobile ? 'full-width' : undefined}
        width={isMobile ? undefined : 520}
        style={isMobile ? undefined : { width: 520, maxWidth: '95vw' }}
      >
        <div className='space-y-3'>
          <div
            className='rounded-lg p-3 flex flex-col gap-2'
            style={{
              background: 'var(--semi-color-fill-0)',
              border: '1px solid var(--semi-color-border)',
            }}
          >
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <Text strong size='small'>
                {t('工单分类')}
              </Text>
              <Tag color='blue' shape='circle' size='small'>
                {t('发票问题')}
              </Tag>
            </div>
            <Text type='tertiary' size='small'>
              {t(
                '为符合税务合规要求，发票仅支持平台已备案类目。提交申请后，当前已填写的发票资料与已选订单将完整保留。',
              )}
            </Text>
          </div>

          <div>
            <div className='text-xs mb-1'>
              {t('期望开票类目')} <Text type='danger'>*</Text>
            </div>
            <Input
              data-testid='category-ticket-desired-input'
              value={categoryTicketForm.desiredCategory}
              onChange={(value) =>
                handleCategoryTicketFieldChange('desiredCategory', value)
              }
              placeholder={t('例如：*研发和技术服务*算力技术服务费')}
              showClear
            />
          </div>

          <div>
            <div className='text-xs mb-1'>
              {t('报销/使用场景说明')} <Text type='danger'>*</Text>
            </div>
            <TextArea
              data-testid='category-ticket-scenario-input'
              value={categoryTicketForm.scenarioDescription}
              onChange={(value) =>
                handleCategoryTicketFieldChange('scenarioDescription', value)
              }
              placeholder={t(
                '请说明财务报销要求、采购合同约定或具体业务使用场景，便于财务快速审核添加',
              )}
              autosize={{ minRows: 3, maxRows: 6 }}
              maxCount={MAX_TICKET_SCENARIO_RUNES}
            />
          </div>

          {categoryTicketError ? (
            <div
              data-testid='category-ticket-error-banner'
              role='alert'
              className='rounded-lg px-3 py-2 flex flex-wrap items-center justify-between gap-2 text-xs'
              style={{
                background: 'var(--semi-color-danger-light-default)',
                border: '1px solid var(--semi-color-danger)',
              }}
            >
              <Text type='danger' size='small'>
                {categoryTicketError}
              </Text>
              <a
                href='/console/tickets'
                target='_blank'
                rel='noopener noreferrer'
                className='font-medium underline'
                style={{ color: 'var(--semi-color-primary)' }}
              >
                {t('前往我的工单处理')}
              </a>
            </div>
          ) : null}
        </div>
      </Modal>
    </>
  );
}
