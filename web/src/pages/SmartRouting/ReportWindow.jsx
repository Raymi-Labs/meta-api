import React from 'react';
import { useTranslation } from 'react-i18next';
import { Banner, Typography } from '@douyinfe/semi-ui';
import { reportPeriod, reportBucketLabel } from './format';

export default function ReportWindow({ data }) {
  const { t, i18n } = useTranslation();
  const period = reportPeriod(data, i18n.language);
  const bucket = reportBucketLabel(t, data?.bucket_seconds);

  return (
    <>
      {period && (
        <Typography.Text type='tertiary' size='small'>
          {t('统计时段')} · {period}
          {bucket && ` · ${bucket}`}
        </Typography.Text>
      )}
      {data?.collection_incomplete && (
        <Banner
          type='warning'
          description={t('部分统计采集延迟或缺失，当前数据仅供参考。')}
        />
      )}
    </>
  );
}
