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
import {
  Button,
  Checkbox,
  Input,
  Modal,
  TextArea,
  Typography,
} from '@douyinfe/semi-ui';

export function InvoiceReviewModal({
  t,
  invoiceReviewState,
  submitInvoiceReview,
  closeInvoiceReviewModal,
  invoiceReviewSubmitting,
  invoiceReviewForm,
  setInvoiceReviewForm,
  setInvoiceReviewFile,
  invoiceReviewFile,
  viewInvoiceDetailBill,
  setInvoiceReviewDetailBillFile,
  invoiceReviewDetailBillFile,
  viewInvoiceServiceConfirmation,
  setInvoiceReviewServiceConfirmationFile,
  invoiceReviewServiceConfirmationFile,
}) {
  const { Text } = Typography;

  return (
    <Modal
      className='topup-history-modal'
      title={t(
        invoiceReviewState.action === 'approve'
          ? '通过发票申请'
          : '驳回发票申请',
      )}
      visible={invoiceReviewState.visible}
      onOk={submitInvoiceReview}
      onCancel={closeInvoiceReviewModal}
      confirmLoading={invoiceReviewSubmitting}
      cancelButtonProps={{ disabled: invoiceReviewSubmitting }}
      closable={!invoiceReviewSubmitting}
      closeOnEsc={!invoiceReviewSubmitting}
      maskClosable={false}
      okButtonProps={
        invoiceReviewState.action === 'reject' ? { type: 'danger' } : undefined
      }
    >
      <fieldset
        disabled={invoiceReviewSubmitting}
        className='space-y-3 border-0 m-0 p-0 min-w-0'
      >
        {invoiceReviewState.action === 'approve' ? (
          <>
            <Input
              placeholder={t('发票链接')}
              value={invoiceReviewForm.invoiceUrl}
              onChange={(value) =>
                setInvoiceReviewForm((prev) => ({
                  ...prev,
                  invoiceUrl: value,
                }))
              }
              showClear
            />
            <Input
              placeholder={t('接收邮箱')}
              value={invoiceReviewForm.invoiceSentTo}
              onChange={(value) =>
                setInvoiceReviewForm((prev) => ({
                  ...prev,
                  invoiceSentTo: value,
                }))
              }
              maxLength={128}
              showClear
            />
            <div
              className='rounded-lg p-3'
              style={{
                background: 'var(--semi-color-fill-0)',
                border: '1px solid var(--semi-color-border)',
              }}
            >
              <div className='text-xs mb-2'>{t('发票 PDF')}</div>
              <input
                type='file'
                className='max-w-full'
                accept='application/pdf,.pdf'
                onChange={(event) =>
                  setInvoiceReviewFile(event.target.files?.[0] || null)
                }
              />
              <div className='mt-2'>
                {invoiceReviewFile ? (
                  <Text size='small' copyable>
                    {invoiceReviewFile.name}
                  </Text>
                ) : (
                  <Text type='tertiary' size='small'>
                    {t('请选择需要发送给用户的发票 PDF，最大 10MB')}
                  </Text>
                )}
              </div>
            </div>
            <Checkbox
              checked={invoiceReviewForm.sendEmail}
              onChange={(event) =>
                setInvoiceReviewForm((prev) => ({
                  ...prev,
                  sendEmail: event.target.checked,
                }))
              }
            >
              {t('通过后自动发送到用户邮箱')}
            </Checkbox>
            <Checkbox
              checked={invoiceReviewForm.sendDetailBill}
              disabled={!invoiceReviewForm.sendEmail}
              onChange={(event) =>
                setInvoiceReviewForm((prev) => ({
                  ...prev,
                  sendDetailBill: event.target.checked,
                }))
              }
            >
              {t('同时发送明细账单 PDF 附件')}
            </Checkbox>
            {invoiceReviewForm.sendEmail && invoiceReviewForm.sendDetailBill ? (
              <div
                className='rounded-lg p-3'
                style={{
                  background: 'var(--semi-color-fill-0)',
                  border: '1px solid var(--semi-color-border)',
                }}
              >
                <div className='mb-2 flex flex-wrap items-center justify-between gap-2'>
                  <Text type='tertiary' size='small'>
                    {t('发送时自动生成明细账单 PDF；也可手动上传替换。')}
                  </Text>
                  <Button
                    size='small'
                    theme='outline'
                    onClick={() =>
                      viewInvoiceDetailBill(invoiceReviewState.record)
                    }
                  >
                    {t('预览明细账单')}
                  </Button>
                </div>
                <input
                  type='file'
                  className='max-w-full'
                  accept='application/pdf,.pdf'
                  onChange={(event) =>
                    setInvoiceReviewDetailBillFile(
                      event.target.files?.[0] || null,
                    )
                  }
                />
                <div className='mt-2'>
                  {invoiceReviewDetailBillFile ? (
                    <Text size='small'>{invoiceReviewDetailBillFile.name}</Text>
                  ) : (
                    <Text type='tertiary' size='small'>
                      {t('未上传替换文件，将自动生成 PDF')}
                    </Text>
                  )}
                </div>
              </div>
            ) : null}
            <Checkbox
              checked={invoiceReviewForm.sendServiceConfirmation}
              disabled={!invoiceReviewForm.sendEmail}
              onChange={(event) =>
                setInvoiceReviewForm((prev) => ({
                  ...prev,
                  sendServiceConfirmation: event.target.checked,
                }))
              }
            >
              {t('同时发送产品明细清单 PDF 附件')}
            </Checkbox>
            {invoiceReviewForm.sendEmail &&
            invoiceReviewForm.sendServiceConfirmation ? (
              <div
                className='rounded-lg p-3'
                style={{
                  background: 'var(--semi-color-fill-0)',
                  border: '1px solid var(--semi-color-border)',
                }}
              >
                <div className='mb-2 flex flex-wrap items-center justify-between gap-2'>
                  <Text type='tertiary' size='small'>
                    {t('发送时自动生成产品明细清单 PDF；也可手动上传替换。')}
                  </Text>
                  <Button
                    size='small'
                    theme='outline'
                    onClick={() =>
                      viewInvoiceServiceConfirmation(invoiceReviewState.record)
                    }
                  >
                    {t('预览产品明细清单')}
                  </Button>
                </div>
                <input
                  type='file'
                  className='max-w-full'
                  accept='application/pdf,.pdf'
                  onChange={(event) =>
                    setInvoiceReviewServiceConfirmationFile(
                      event.target.files?.[0] || null,
                    )
                  }
                />
                <div className='mt-2'>
                  {invoiceReviewServiceConfirmationFile ? (
                    <Text size='small'>
                      {invoiceReviewServiceConfirmationFile.name}
                    </Text>
                  ) : (
                    <Text type='tertiary' size='small'>
                      {t('未上传替换文件，将自动生成 PDF')}
                    </Text>
                  )}
                </div>
              </div>
            ) : null}
          </>
        ) : null}
        <TextArea
          placeholder={t(
            invoiceReviewState.action === 'approve'
              ? '审核备注，可选'
              : '驳回原因，必填',
          )}
          value={invoiceReviewForm.adminRemark}
          onChange={(value) =>
            setInvoiceReviewForm((prev) => ({
              ...prev,
              adminRemark: value,
            }))
          }
          maxCount={1000}
          autosize
        />
      </fieldset>
    </Modal>
  );
}
export function InvoiceResendModal({
  t,
  isMobile,
  invoiceEmailState,
  submitResendInvoiceEmail,
  closeResendInvoiceEmailModal,
  setInvoiceEmailState,
  viewInvoiceDetailBill,
  viewInvoiceServiceConfirmation,
}) {
  const { Text } = Typography;

  return (
    <Modal
      className='topup-history-modal'
      title={t('重发发票邮件')}
      size={isMobile ? 'full-width' : 'small'}
      visible={invoiceEmailState.visible}
      onOk={submitResendInvoiceEmail}
      onCancel={closeResendInvoiceEmailModal}
      okText={t('重新发送')}
      confirmLoading={invoiceEmailState.submitting}
      cancelButtonProps={{ disabled: invoiceEmailState.submitting }}
      closable={!invoiceEmailState.submitting}
      closeOnEsc={!invoiceEmailState.submitting}
      maskClosable={false}
    >
      <fieldset
        disabled={invoiceEmailState.submitting}
        className='space-y-3 border-0 m-0 p-0 min-w-0'
      >
        <Text type='secondary'>
          {t(
            '重发时复用已保存的附件，缺失的明细账单和产品明细清单会自动生成；支持修改收件邮箱或上传替换文件。',
          )}
        </Text>
        <Input
          value={invoiceEmailState.invoiceSentTo}
          onChange={(value) =>
            setInvoiceEmailState((prev) => ({
              ...prev,
              invoiceSentTo: value,
            }))
          }
          placeholder={t('发票接收邮箱')}
          type='email'
          maxLength={128}
          showClear
        />
        <Checkbox
          checked={invoiceEmailState.sendDetailBill}
          onChange={(event) =>
            setInvoiceEmailState((prev) => ({
              ...prev,
              sendDetailBill: event.target.checked,
            }))
          }
        >
          {t('同时发送明细账单 PDF 附件')}
        </Checkbox>
        {invoiceEmailState.sendDetailBill ? (
          <div
            className='rounded-lg p-3'
            style={{
              background: 'var(--semi-color-fill-0)',
              border: '1px solid var(--semi-color-border)',
            }}
          >
            <div className='mb-2 flex flex-wrap items-center justify-between gap-2'>
              <Text type='tertiary' size='small'>
                {t(
                  invoiceEmailState.record?.detail_bill_file_name
                    ? '将复用已保存的 PDF；如需更换，可上传新文件。'
                    : '发送时将自动生成并保存此附件，无需另存或上传。',
                )}
              </Text>
              <Button
                size='small'
                theme='outline'
                onClick={() => viewInvoiceDetailBill(invoiceEmailState.record)}
              >
                {t('预览明细账单')}
              </Button>
            </div>
            <input
              type='file'
              className='max-w-full'
              accept='application/pdf,.pdf'
              onChange={(event) =>
                setInvoiceEmailState((prev) => ({
                  ...prev,
                  detailBillFile: event.target.files?.[0] || null,
                }))
              }
            />
            <div className='mt-2 break-all'>
              {invoiceEmailState.detailBillFile ? (
                <Text size='small'>
                  {invoiceEmailState.detailBillFile.name}
                </Text>
              ) : (
                <Text type='tertiary' size='small'>
                  {invoiceEmailState.record?.detail_bill_file_name
                    ? t('已保存：{{filename}}', {
                        filename:
                          invoiceEmailState.record.detail_bill_file_name,
                      })
                    : t('未上传替换文件，将自动生成 PDF')}
                </Text>
              )}
            </div>
          </div>
        ) : null}
        <Checkbox
          checked={invoiceEmailState.sendServiceConfirmation}
          onChange={(event) =>
            setInvoiceEmailState((prev) => ({
              ...prev,
              sendServiceConfirmation: event.target.checked,
            }))
          }
        >
          {t('同时发送产品明细清单 PDF 附件')}
        </Checkbox>
        {invoiceEmailState.sendServiceConfirmation ? (
          <div
            className='rounded-lg p-3'
            style={{
              background: 'var(--semi-color-fill-0)',
              border: '1px solid var(--semi-color-border)',
            }}
          >
            <div className='mb-2 flex flex-wrap items-center justify-between gap-2'>
              <Text type='tertiary' size='small'>
                {t(
                  invoiceEmailState.record?.service_confirmation_file_name
                    ? '将复用已保存的 PDF；如需更换，可上传新文件。'
                    : '发送时将自动生成并保存此附件，无需另存或上传。',
                )}
              </Text>
              <Button
                size='small'
                theme='outline'
                onClick={() =>
                  viewInvoiceServiceConfirmation(invoiceEmailState.record)
                }
              >
                {t('预览产品明细清单')}
              </Button>
            </div>
            <input
              type='file'
              className='max-w-full'
              accept='application/pdf,.pdf'
              onChange={(event) =>
                setInvoiceEmailState((prev) => ({
                  ...prev,
                  serviceConfirmationFile: event.target.files?.[0] || null,
                }))
              }
            />
            <div className='mt-2 break-all'>
              {invoiceEmailState.serviceConfirmationFile ? (
                <Text size='small'>
                  {invoiceEmailState.serviceConfirmationFile.name}
                </Text>
              ) : (
                <Text type='tertiary' size='small'>
                  {invoiceEmailState.record?.service_confirmation_file_name
                    ? t('已保存：{{filename}}', {
                        filename:
                          invoiceEmailState.record
                            .service_confirmation_file_name,
                      })
                    : t('未上传替换文件，将自动生成 PDF')}
                </Text>
              )}
            </div>
          </div>
        ) : null}
      </fieldset>
    </Modal>
  );
}
