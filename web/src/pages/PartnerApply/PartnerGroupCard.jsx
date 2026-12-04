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
import { useTranslation } from 'react-i18next';
import {
  Button,
  Input,
  InputNumber,
  Select,
  TagInput,
  TextArea,
} from '@douyinfe/semi-ui';
import { Trash2 } from 'lucide-react';
import {
  PARTNER_LIMITS,
  PARTNER_MAX_MODELS,
  PARTNER_MAX_RATIO,
  PARTNER_PLATFORMS,
  normalizePartnerModels,
  partnerOptions,
} from './partnerApplyShared';

export function PartnerField({
  id,
  label,
  required,
  error,
  full,
  children,
  className = '',
}) {
  const { t } = useTranslation();
  return (
    <div
      className={`partner-apply-field ${full ? 'partner-apply-field-full' : ''} ${className}`}
    >
      <label className='partner-apply-label' htmlFor={id} id={`${id}-label`}>
        {label}
        {required && <em aria-hidden='true'>*</em>}
      </label>
      {children}
      {error && (
        <span className='partner-apply-field-error' id={`${id}-error`}>
          {t(error.message, error.params)}
        </span>
      )}
    </div>
  );
}

export default function PartnerGroupCard({
  group,
  index,
  errors,
  disabled,
  canRemove,
  onChange,
  onRemove,
}) {
  const { t } = useTranslation();
  const prefix = `partner-group-${group.key}`;
  const error = (field) => errors[`groups.${index}.${field}`];
  const update = (patch) => onChange(group.key, patch);
  return (
    <fieldset
      className='partner-apply-group'
      aria-label={t('分组 {{index}}', { index: index + 1 })}
    >
      <span className='partner-apply-group-index' aria-hidden='true'>
        #{index + 1}
      </span>
      <div className='partner-apply-group-row'>
        <PartnerField
          id={`${prefix}-name`}
          label={t('分组名称')}
          required
          error={error('name')}
        >
          <Input
            id={`${prefix}-name`}
            value={group.name}
            maxLength={PARTNER_LIMITS.groupName}
            disabled={disabled}
            placeholder={t('例如：Claude 官转')}
            validateStatus={error('name') ? 'error' : 'default'}
            aria-invalid={!!error('name')}
            onChange={(name) => update({ name })}
          />
        </PartnerField>
        <PartnerField
          id={`${prefix}-platform`}
          label={t('平台')}
          required
          error={error('platform')}
        >
          <Select
            id={`${prefix}-platform`}
            aria-label={t('平台')}
            filter
            value={group.platform || undefined}
            disabled={disabled}
            placeholder={t('请选择平台')}
            validateStatus={error('platform') ? 'error' : 'default'}
            optionList={partnerOptions(PARTNER_PLATFORMS, t)}
            emptyContent={t('暂无匹配的平台')}
            onChange={(platform) => update({ platform })}
          />
        </PartnerField>
        <PartnerField
          id={`${prefix}-ratio`}
          label={t('倍率')}
          required
          error={error('ratio')}
        >
          <InputNumber
            id={`${prefix}-ratio`}
            aria-label={t('倍率')}
            value={group.ratio}
            min={0}
            max={PARTNER_MAX_RATIO}
            step={0.1}
            disabled={disabled}
            validateStatus={error('ratio') ? 'error' : 'default'}
            onNumberChange={(ratio) => update({ ratio })}
            onChange={(value) => {
              if (value === '' || value === null) update({ ratio: null });
            }}
          />
        </PartnerField>
        <Button
          className='partner-apply-group-delete'
          type='danger'
          theme='borderless'
          icon={<Trash2 size={16} aria-hidden='true' />}
          disabled={disabled || !canRemove}
          aria-label={
            canRemove
              ? t('删除第 {{index}} 个分组', { index: index + 1 })
              : t('至少保留一个分组')
          }
          title={canRemove ? t('删除分组') : t('至少保留一个分组')}
          onClick={() => onRemove(group.key)}
        />
      </div>
      <PartnerField
        id={`${prefix}-models`}
        label={t('主要模型')}
        error={error('models')}
      >
        <TagInput
          id={`${prefix}-models`}
          aria-label={t('主要模型')}
          value={group.models}
          max={PARTNER_MAX_MODELS}
          maxLength={PARTNER_LIMITS.modelName}
          allowDuplicates={false}
          addOnBlur
          separator={[',', '，']}
          disabled={disabled}
          placeholder={t('输入模型名称后按回车')}
          onChange={(models) =>
            update({
              models: normalizePartnerModels(models).slice(
                0,
                PARTNER_MAX_MODELS,
              ),
            })
          }
        />
      </PartnerField>
      <PartnerField
        id={`${prefix}-description`}
        label={t('说明信息')}
        error={error('description')}
      >
        <TextArea
          id={`${prefix}-description`}
          value={group.description}
          rows={2}
          autosize={{ minRows: 2, maxRows: 6 }}
          maxCount={PARTNER_LIMITS.description}
          maxLength={PARTNER_LIMITS.description}
          disabled={disabled}
          placeholder={t(
            '是否保真、可否外接、注入情况、是否可蒸馏、并发上限等',
          )}
          onChange={(description) => update({ description })}
        />
      </PartnerField>
    </fieldset>
  );
}
