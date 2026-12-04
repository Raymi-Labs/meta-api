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

import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Banner, Button, Input, Select, TextArea } from '@douyinfe/semi-ui';
import {
  AlertTriangle,
  FileText,
  Handshake,
  MessageSquare,
  Plus,
  Scale,
  Send,
} from 'lucide-react';
import { API } from '../../helpers/apiCore';
import { showSuccess } from '../../helpers/toast';
import PartnerGroupCard, { PartnerField } from './PartnerGroupCard';
import PartnerSubmissions from './PartnerSubmissions';
import {
  PARTNER_CONTACT_TYPES,
  PARTNER_LIMITS,
  PARTNER_MAX_GROUPS,
  emptyPartnerForm,
  newPartnerGroup,
  partnerErrorMessage,
  partnerOptions,
  validatePartnerForm,
} from './partnerApplyShared';
import './partner-apply.css';

const HISTORY_PAGE_SIZE = 10;

export default function PartnerApply() {
  const { t } = useTranslation();
  const [form, setForm] = useState(emptyPartnerForm);
  const [errors, setErrors] = useState({});
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState('');
  const [history, setHistory] = useState({ items: [], total: 0 });
  const [historyPage, setHistoryPage] = useState(1);
  const [historyLoading, setHistoryLoading] = useState(true);
  const [historyError, setHistoryError] = useState('');
  const historyGeneration = useRef(0);
  const formRef = useRef(null);

  const loadHistory = useCallback(
    async (page) => {
      const generation = ++historyGeneration.current;
      setHistoryLoading(true);
      setHistoryError('');
      try {
        const response = await API.get('/api/partner-apply', {
          params: { page, page_size: HISTORY_PAGE_SIZE },
          disableDuplicate: true,
          skipErrorHandler: true,
        });
        if (generation !== historyGeneration.current) return;
        if (!response.data?.success)
          throw new Error(response.data?.message || t('加载失败'));
        const data = response.data.data || {};
        setHistory({
          items: Array.isArray(data.items) ? data.items : [],
          total: Number(data.total) || 0,
        });
        setHistoryPage(page);
      } catch (failure) {
        if (generation !== historyGeneration.current) return;
        setHistoryError(partnerErrorMessage(failure, t('加载失败')));
      } finally {
        if (generation === historyGeneration.current) setHistoryLoading(false);
      }
    },
    [t],
  );

  useEffect(() => {
    void loadHistory(1);
    return () => {
      historyGeneration.current += 1;
    };
  }, [loadHistory]);

  const clearError = (...keys) => {
    setErrors((current) => {
      if (!keys.some((key) => current[key]) && !current.form) return current;
      const next = { ...current };
      keys.forEach((key) => delete next[key]);
      delete next.form;
      return next;
    });
    setSubmitError('');
  };

  const setField = (key) => (value) => {
    setForm((current) => ({ ...current, [key]: value }));
    clearError(key);
  };

  const updateGroup = (key, patch) => {
    const index = form.groups.findIndex((group) => group.key === key);
    clearError(
      ...Object.keys(patch).map((field) => `groups.${index}.${field}`),
    );
    setForm((current) => ({
      ...current,
      groups: current.groups.map((group) =>
        group.key === key ? { ...group, ...patch } : group,
      ),
    }));
  };

  const addGroup = () => {
    setForm((current) =>
      current.groups.length >= PARTNER_MAX_GROUPS
        ? current
        : { ...current, groups: [...current.groups, newPartnerGroup()] },
    );
  };

  const removeGroup = (key) => {
    setForm((current) =>
      current.groups.length <= 1
        ? current
        : {
            ...current,
            groups: current.groups.filter((group) => group.key !== key),
          },
    );
    // 分组下标变化后旧的分组错误不再对应，统一清空待下次提交重新校验。
    setErrors((current) =>
      Object.fromEntries(
        Object.entries(current).filter(
          ([field]) => !field.startsWith('groups'),
        ),
      ),
    );
  };

  const focusFirstError = (nextErrors) => {
    requestAnimationFrame(() => {
      const first = Object.keys(nextErrors)[0];
      if (!first || !formRef.current) return;
      const match = first.match(/^groups\.(\d+)\.(\w+)$/);
      let id = `partner-${first.replace('_', '-')}`;
      if (match) {
        const group = form.groups[Number(match[1])];
        if (group) id = `partner-group-${group.key}-${match[2]}`;
      }
      const target =
        formRef.current.querySelector(`#${CSS.escape(id)}`) ||
        formRef.current.querySelector(`[aria-labelledby="${id}-label"]`);
      const focusable = target?.matches?.('input,textarea,button,[tabindex]')
        ? target
        : target?.querySelector?.('input,textarea,[tabindex]');
      (focusable || target)?.scrollIntoView?.({
        block: 'center',
        behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches
          ? 'auto'
          : 'smooth',
      });
      focusable?.focus?.({ preventScroll: true });
    });
  };

  const submit = async (event) => {
    event.preventDefault();
    if (submitting) return;
    const { errors: nextErrors, payload } = validatePartnerForm(form);
    setErrors(nextErrors);
    setSubmitError('');
    if (Object.keys(nextErrors).length) {
      if (nextErrors.form) setSubmitError(t(nextErrors.form.message));
      focusFirstError(nextErrors);
      return;
    }
    setSubmitting(true);
    try {
      const response = await API.post('/api/partner-apply', payload, {
        skipErrorHandler: true,
      });
      if (!response.data?.success)
        throw new Error(response.data?.message || t('提交失败'));
      showSuccess(t('提交成功，管理员会通过您留下的联系方式与您联系'));
      setForm(emptyPartnerForm());
      setErrors({});
      void loadHistory(1);
    } catch (failure) {
      setSubmitError(partnerErrorMessage(failure, t('提交失败')));
    } finally {
      setSubmitting(false);
    }
  };

  const groupCount = form.groups.length;
  const steps = [
    {
      icon: FileText,
      title: t('提交报价'),
      text: t('填写站点信息和可提供的分组倍率。'),
    },
    {
      icon: Scale,
      title: t('平台比价'),
      text: t('平台会对比各站点报价。'),
    },
    {
      icon: MessageSquare,
      title: t('联系合作'),
      text: t('合适的话，管理员会通过您留下的联系方式联系您。'),
    },
  ];

  return (
    <div className='partner-apply-page'>
      <h1>{t('供货商申请')}</h1>

      <section className='partner-apply-card partner-apply-intro'>
        <div className='partner-apply-intro-lead'>
          <span className='partner-apply-badge' aria-hidden='true'>
            <Handshake size={20} />
          </span>
          <h2>{t('提供您的上游，开启合作')}</h2>
          <p>
            {t(
              '告诉我们您的站点、可提供的分组和各分组的倍率，无需提供 API 密钥。',
            )}
          </p>
        </div>
        <ol className='partner-apply-steps' aria-label={t('合作流程')}>
          {steps.map(({ icon: Icon, title, text }) => (
            <li className='partner-apply-step' key={title}>
              <span className='partner-apply-step-icon' aria-hidden='true'>
                <Icon size={16} />
              </span>
              <div className='partner-apply-step-text'>
                <strong>{title}</strong>
                <span>{text}</span>
              </div>
            </li>
          ))}
        </ol>
      </section>

      <form
        ref={formRef}
        className='partner-apply-card partner-apply-form'
        onSubmit={submit}
        noValidate
        aria-label={t('供货商申请表单')}
      >
        <div className='partner-apply-warning' role='note'>
          <AlertTriangle size={16} aria-hidden='true' />
          <div>
            <p>{t('请勿在此填写 API 密钥。')}</p>
            <p>{t('提交后无法修改，请确认无误再提交。')}</p>
          </div>
        </div>

        <section
          className='partner-apply-section'
          aria-labelledby='partner-site'
        >
          <div className='partner-apply-section-head'>
            <h3 id='partner-site'>{t('站点信息')}</h3>
          </div>
          <div className='partner-apply-grid'>
            <PartnerField
              id='partner-site-name'
              label={t('站点名称')}
              required
              error={errors.site_name}
            >
              <Input
                id='partner-site-name'
                value={form.site_name}
                maxLength={PARTNER_LIMITS.siteName}
                disabled={submitting}
                placeholder={t('您的站点名称')}
                validateStatus={errors.site_name ? 'error' : 'default'}
                aria-invalid={!!errors.site_name}
                onChange={setField('site_name')}
              />
            </PartnerField>
            <PartnerField
              id='partner-site-url'
              label={t('站点地址')}
              error={errors.site_url}
            >
              <Input
                id='partner-site-url'
                type='url'
                inputMode='url'
                value={form.site_url}
                maxLength={PARTNER_LIMITS.siteURL}
                disabled={submitting}
                placeholder='https://'
                validateStatus={errors.site_url ? 'error' : 'default'}
                aria-invalid={!!errors.site_url}
                onChange={setField('site_url')}
              />
            </PartnerField>
            <PartnerField
              id='partner-contact-type'
              label={t('联系方式类型')}
              required
              error={errors.contact_type}
            >
              <Select
                id='partner-contact-type'
                aria-label={t('联系方式类型')}
                value={form.contact_type}
                disabled={submitting}
                optionList={partnerOptions(PARTNER_CONTACT_TYPES, t)}
                onChange={setField('contact_type')}
              />
            </PartnerField>
            <PartnerField
              id='partner-contact'
              label={t('联系方式')}
              required
              error={errors.contact}
            >
              <Input
                id='partner-contact'
                value={form.contact}
                maxLength={PARTNER_LIMITS.contact}
                disabled={submitting}
                placeholder={t('管理员将通过该方式联系您')}
                validateStatus={errors.contact ? 'error' : 'default'}
                aria-invalid={!!errors.contact}
                onChange={setField('contact')}
              />
            </PartnerField>
            <PartnerField
              id='partner-note'
              label={t('备注')}
              error={errors.note}
              full
            >
              <TextArea
                id='partner-note'
                value={form.note}
                rows={3}
                autosize={{ minRows: 3, maxRows: 8 }}
                maxCount={PARTNER_LIMITS.note}
                maxLength={PARTNER_LIMITS.note}
                disabled={submitting}
                placeholder={t('充值比例、结算方式等任何想说明的内容')}
                onChange={setField('note')}
              />
            </PartnerField>
          </div>
        </section>

        <section
          className='partner-apply-section'
          aria-labelledby='partner-groups'
        >
          <div className='partner-apply-section-head'>
            <h3 id='partner-groups'>{t('可提供的分组')}</h3>
            <span className='partner-apply-count' aria-live='polite'>
              {t('{{count}} / 最多 {{max}}', {
                count: groupCount,
                max: PARTNER_MAX_GROUPS,
              })}
            </span>
          </div>
          <div className='partner-apply-groups'>
            {form.groups.map((group, index) => (
              <PartnerGroupCard
                key={group.key}
                group={group}
                index={index}
                errors={errors}
                disabled={submitting}
                canRemove={groupCount > 1}
                onChange={updateGroup}
                onRemove={removeGroup}
              />
            ))}
          </div>
        </section>

        {submitError && (
          <Banner
            type='danger'
            closeIcon={null}
            description={submitError}
            role='alert'
          />
        )}

        <div className='partner-apply-actions'>
          <Button
            className='partner-apply-add'
            icon={<Plus size={16} aria-hidden='true' />}
            disabled={submitting || groupCount >= PARTNER_MAX_GROUPS}
            onClick={addGroup}
          >
            {t('添加分组')}
          </Button>
          <Button
            theme='solid'
            type='primary'
            htmlType='submit'
            loading={submitting}
            icon={<Send size={16} aria-hidden='true' />}
          >
            {t('提交')}
          </Button>
        </div>
      </form>

      <PartnerSubmissions
        items={history.items}
        total={history.total}
        page={historyPage}
        pageSize={HISTORY_PAGE_SIZE}
        loading={historyLoading}
        error={historyError}
        onRetry={() => void loadHistory(historyPage)}
        onPageChange={(page) => void loadHistory(page)}
      />
    </div>
  );
}
