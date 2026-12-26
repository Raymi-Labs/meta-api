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

import React, { useRef, useEffect, useState, useContext } from 'react';
import {
  Button,
  Typography,
  Form,
  Radio,
  Toast,
  Switch,
} from '@douyinfe/semi-ui';
import { IconMail, IconKey, IconBell, IconLink } from '@douyinfe/semi-icons';
import { Bell, DollarSign, Lock, SlidersHorizontal } from 'lucide-react';
import {
  renderQuotaWithPrompt,
  API,
  showSuccess,
  showError,
} from '../../../../helpers';
import CodeViewer from '../../../playground/CodeViewer';
import QuotaNoticeHistory from '../../../common/QuotaNoticeHistory';
import {
  ADMIN_PERMISSIONS,
  hasAdminPerm,
} from '../../../../helpers/adminPermissions';
import { StatusContext } from '../../../../context/Status';
import { UserContext } from '../../../../context/User';
import {
  mergeAdminConfig,
  useSidebar,
} from '../../../../hooks/common/useSidebar';

const NotificationSettings = ({
  t,
  notificationSettings,
  handleNotificationSettingChange,
  saveNotificationSettings,
  runSerializedSettingSave,
  savingSettingSection = null,
  userPermissions,
}) => {
  const isSavingAnySetting = Boolean(savingSettingSection);
  const formApiRef = useRef(null);
  const [statusState] = useContext(StatusContext);
  const [userState] = useContext(UserContext);
  const isAdminOrRoot = hasAdminPerm(
    ADMIN_PERMISSIONS.CHANNEL_READ,
    userState?.user,
  );

  // 左侧边栏设置相关状态
  const [sidebarModulesUser, setSidebarModulesUser] = useState(() =>
    mergeAdminConfig(null),
  );
  const [sidebarConfigLoaded, setSidebarConfigLoaded] = useState(false);
  const [sidebarLoadError, setSidebarLoadError] = useState(false);
  const [sidebarReloadToken, setSidebarReloadToken] = useState(0);
  const [adminConfig, setAdminConfig] = useState(null);
  const sidebarVersionRef = useRef(0);
  const sidebarFetchSeqRef = useRef(0);
  const sidebarUserIdRef = useRef(userState?.user?.id ?? null);

  // 使用后端权限验证替代前端角色判断
  const {
    hasSidebarSettingsPermission,
    isSidebarSectionAllowed,
    isSidebarModuleAllowed,
  } = userPermissions;

  // 使用useSidebar钩子获取刷新方法
  const { refreshUserConfig } = useSidebar();

  // 左侧边栏设置处理函数
  const handleSectionChange = (sectionKey) => {
    return (checked) => {
      if (!sidebarConfigLoaded) return;
      sidebarVersionRef.current += 1;
      const newModules = {
        ...sidebarModulesUser,
        [sectionKey]: {
          ...sidebarModulesUser[sectionKey],
          enabled: checked,
        },
      };
      setSidebarModulesUser(newModules);
    };
  };

  const handleModuleChange = (sectionKey, moduleKey) => {
    return (checked) => {
      if (!sidebarConfigLoaded) return;
      sidebarVersionRef.current += 1;
      const newModules = {
        ...sidebarModulesUser,
        [sectionKey]: {
          ...sidebarModulesUser[sectionKey],
          [moduleKey]: checked,
        },
      };
      setSidebarModulesUser(newModules);
    };
  };

  const saveSidebarSettings = async () => {
    if (!sidebarConfigLoaded) return;
    const execute = async () => {
      try {
        const res = await API.put('/api/user/self', {
          sidebar_modules: JSON.stringify(sidebarModulesUser),
        });
        if (res.data.success) {
          sidebarVersionRef.current += 1;
          sidebarFetchSeqRef.current += 1;
          showSuccess(t('侧边栏设置保存成功'));
          await refreshUserConfig();
          return true;
        }
        showError(res.data.message);
        return false;
      } catch (error) {
        showError(t('保存失败'));
        return false;
      }
    };
    if (runSerializedSettingSave) {
      await runSerializedSettingSave('sidebar', execute);
      return;
    }
    await execute();
  };

  const resetSidebarModules = () => {
    if (!sidebarConfigLoaded) return;
    sidebarVersionRef.current += 1;
    const defaultConfig = mergeAdminConfig(null);
    setSidebarModulesUser(defaultConfig);
  };

  // 加载左侧边栏配置：仅在真实配置加载完成后才开放编辑与保存，避免默认兜底覆写已有偏好
  useEffect(() => {
    let active = true;
    const currentUserId = userState?.user?.id ?? null;
    if (sidebarUserIdRef.current !== currentUserId) {
      sidebarUserIdRef.current = currentUserId;
      sidebarVersionRef.current = 0;
      setSidebarConfigLoaded(false);
    }
    setSidebarLoadError(false);
    const seq = ++sidebarFetchSeqRef.current;
    const versionAtStart = sidebarVersionRef.current;
    const loadSidebarConfigs = async () => {
      try {
        // 获取管理员全局配置
        if (statusState?.status?.SidebarModulesAdmin) {
          try {
            const adminConf = JSON.parse(
              statusState.status.SidebarModulesAdmin,
            );
            if (active) setAdminConfig(mergeAdminConfig(adminConf));
          } catch (error) {
            if (active) setAdminConfig(mergeAdminConfig(null));
          }
        } else if (active) {
          setAdminConfig(mergeAdminConfig(null));
        }

        // 获取用户个人配置
        const userRes = await API.get('/api/user/self', {
          disableDuplicate: true,
        });
        if (
          !active ||
          seq !== sidebarFetchSeqRef.current ||
          versionAtStart !== sidebarVersionRef.current
        ) {
          return;
        }
        if (
          currentUserId != null &&
          userRes.data?.data?.id !== undefined &&
          userRes.data.data.id !== currentUserId
        ) {
          return;
        }
        if (!userRes.data?.success) {
          setSidebarLoadError(true);
          return;
        }
        if (userRes.data.data?.sidebar_modules) {
          let userConf;
          if (typeof userRes.data.data.sidebar_modules === 'string') {
            userConf = JSON.parse(userRes.data.data.sidebar_modules);
          } else {
            userConf = userRes.data.data.sidebar_modules;
          }
          setSidebarModulesUser(mergeAdminConfig(userConf));
        } else {
          setSidebarModulesUser(mergeAdminConfig(null));
        }
        setSidebarConfigLoaded(true);
      } catch (error) {
        if (active && seq === sidebarFetchSeqRef.current) {
          setSidebarLoadError(true);
        }
        console.error('加载边栏配置失败:', error);
      }
    };

    loadSidebarConfigs();
    return () => {
      active = false;
    };
  }, [statusState, userState?.user?.id, sidebarReloadToken]);

  // 初始化表单值
  useEffect(() => {
    if (formApiRef.current && notificationSettings) {
      formApiRef.current.setValues(notificationSettings);
    }
  }, [notificationSettings]);

  // 处理表单字段变化
  const handleFormChange = (field, value) => {
    handleNotificationSettingChange(field, value);
  };

  // 检查功能是否被管理员允许
  const isAllowedByAdmin = (sectionKey, moduleKey = null) => {
    if (!adminConfig) return true;

    if (moduleKey) {
      return (
        adminConfig[sectionKey]?.enabled && adminConfig[sectionKey]?.[moduleKey]
      );
    } else {
      return adminConfig[sectionKey]?.enabled;
    }
  };

  // 区域配置数据（根据权限过滤）
  const sectionConfigs = [
    {
      key: 'chat',
      title: t('创作空间'),
      modules: [
        {
          key: 'imagePlayground',
          title: t('元衡生图'),
          description: t('图片生成工作台'),
        },
        { key: 'chat', title: t('模型体验') },
      ],
    },
    {
      key: 'console',
      title: t('控制台区域'),
      description: t('数据管理和日志查看'),
      modules: [
        { key: 'detail', title: t('数据看板'), description: t('系统数据统计') },
        { key: 'token', title: t('令牌管理'), description: t('API令牌管理') },
        { key: 'log', title: t('使用日志'), description: t('API使用记录') },
        {
          key: 'tickets',
          title: t('我的工单'),
          description: t('工单提交与跟踪'),
        },
        {
          key: 'midjourney',
          title: t('绘图日志'),
          description: t('绘图任务记录'),
        },
        { key: 'task', title: t('任务日志'), description: t('系统任务记录') },
      ],
    },
    {
      key: 'personal',
      title: t('个人中心区域'),
      description: t('用户个人功能'),
      modules: [
        {
          key: 'overview',
          title: t('个人总览'),
          description: t('个人用量与令牌概况'),
        },
        { key: 'topup', title: t('钱包管理'), description: t('余额充值管理') },
        {
          key: 'partnerApply',
          title: t('供货商申请'),
          description: t('提交上游供货报价'),
        },
        {
          key: 'personal',
          title: t('个人设置'),
          description: t('个人信息设置'),
        },
      ],
    },
    // 管理员区域：根据后端权限控制显示
    {
      key: 'admin',
      title: t('管理员区域'),
      description: t('系统管理功能'),
      modules: [
        { key: 'channel', title: t('渠道管理'), description: t('API渠道配置') },
        { key: 'models', title: t('模型管理'), description: t('AI模型配置') },
        {
          key: 'deployment',
          title: t('模型部署'),
          description: t('模型部署管理'),
        },
        {
          key: 'subscription',
          title: t('订阅管理'),
          description: t('订阅套餐管理'),
        },
        {
          key: 'redemption',
          title: t('兑换码管理'),
          description: t('兑换码生成管理'),
        },
        { key: 'user', title: t('用户管理'), description: t('用户账户管理') },
        {
          key: 'ticketAdmin',
          title: t('工单管理'),
          description: t('工单、供货商申请与客户端反馈'),
        },
        {
          key: 'smartRouting',
          title: t('智能路由'),
          description: t('线路观测'),
        },
        {
          key: 'setting',
          title: t('系统设置'),
          description: t('系统参数配置'),
        },
      ],
    },
  ]
    .filter((section) => {
      // 使用后端权限验证替代前端角色判断
      return isSidebarSectionAllowed(section.key);
    })
    .map((section) => ({
      ...section,
      modules: section.modules.filter((module) =>
        isSidebarModuleAllowed(section.key, module.key),
      ),
    }))
    .filter(
      (section) =>
        // 过滤掉没有可用模块的区域
        section.modules.length > 0 && isAllowedByAdmin(section.key),
    );

  // 分组提交：仅通知分组触发通知字段校验；价格与隐私独立保存，不提交其他分组未保存草稿
  const handleSaveSection = (section) => {
    if (isSavingAnySetting) return;
    if (section === 'notification' && formApiRef.current) {
      const fieldsToValidate = ['warningType', 'warningThreshold'];
      if (notificationSettings.warningType === 'webhook') {
        fieldsToValidate.push('webhookUrl');
      } else if (notificationSettings.warningType === 'bark') {
        fieldsToValidate.push('barkUrl');
      } else if (notificationSettings.warningType === 'gotify') {
        fieldsToValidate.push('gotifyUrl', 'gotifyToken');
      }
      formApiRef.current
        .validate(fieldsToValidate)
        .then(() => {
          saveNotificationSettings('notification');
        })
        .catch((errors) => {
          console.log('表单验证失败:', errors);
          Toast.error(t('请检查表单填写是否正确'));
        });
      return;
    }
    saveNotificationSettings(section);
  };

  return (
    <>
      <Form
        className='personal-settings-form-group'
        getFormApi={(api) => (formApiRef.current = api)}
        initValues={notificationSettings}
        onSubmit={() => handleSaveSection('notification')}
      >
        {() => (
          <>
            <section
              id='personal-section-notification'
              className='personal-panel personal-section'
            >
              <header className='personal-section-head'>
                <h2 className='personal-heading'>
                  <Bell size={18} />
                  {t('通知配置')}
                </h2>
              </header>
              <div className='personal-notification-grid'>
                <div className='personal-notification-fields'>
                  <Form.RadioGroup
                    field='warningType'
                    label={t('通知方式')}
                    initValue={notificationSettings.warningType}
                    onChange={(value) => handleFormChange('warningType', value)}
                    rules={[{ required: true, message: t('请选择通知方式') }]}
                  >
                    <Radio value='email'>{t('邮件通知')}</Radio>
                    <Radio value='webhook'>{t('Webhook通知')}</Radio>
                    <Radio value='bark'>{t('Bark通知')}</Radio>
                    <Radio value='gotify'>{t('Gotify通知')}</Radio>
                  </Form.RadioGroup>

                  <Form.AutoComplete
                    field='warningThreshold'
                    label={
                      <span>
                        {t('额度预警阈值')}{' '}
                        {renderQuotaWithPrompt(
                          notificationSettings.warningThreshold,
                        )}
                      </span>
                    }
                    placeholder={t('请输入预警额度')}
                    data={[
                      { value: 100000, label: '0.2$' },
                      { value: 500000, label: '1$' },
                      { value: 1000000, label: '2$' },
                      { value: 5000000, label: '10$' },
                    ]}
                    onChange={(val) =>
                      handleFormChange('warningThreshold', val)
                    }
                    prefix={<IconBell />}
                    extraText={t(
                      '当钱包或订阅剩余额度低于此数值时，系统将通过选择的方式发送通知',
                    )}
                    style={{ width: '100%', maxWidth: '300px' }}
                    rules={[
                      { required: true, message: t('请输入预警阈值') },
                      {
                        validator: (rule, value) => {
                          const numValue = Number(value);
                          if (isNaN(numValue) || numValue <= 0) {
                            return Promise.reject(t('预警阈值必须为正数'));
                          }
                          return Promise.resolve();
                        },
                      },
                    ]}
                  />

                  <Form.Switch
                    field='quotaBlockedNotifyEnabled'
                    label={t('额度不足导致调用失败时提醒')}
                    checkedText={t('开')}
                    uncheckedText={t('关')}
                    onChange={(value) =>
                      handleFormChange('quotaBlockedNotifyEnabled', value)
                    }
                    extraText={t(
                      '持续失败后提醒一次；30分钟后仍失败再提醒，之后至少间隔6小时。按用户合并，滚动24小时最多4次。',
                    )}
                  />

                  {isAdminOrRoot && (
                    <Form.Switch
                      field='upstreamModelUpdateNotifyEnabled'
                      label={t('接收上游模型更新通知')}
                      checkedText={t('开')}
                      uncheckedText={t('关')}
                      onChange={(value) =>
                        handleFormChange(
                          'upstreamModelUpdateNotifyEnabled',
                          value,
                        )
                      }
                      extraText={t(
                        '仅管理员可用。开启后，当系统定时检测全部渠道发现上游模型变更或检测异常时，将按你选择的通知方式发送汇总通知；渠道或模型过多时会自动省略部分明细。',
                      )}
                    />
                  )}

                  {/* 邮件通知设置 */}
                  {notificationSettings.warningType === 'email' && (
                    <Form.Input
                      field='notificationEmail'
                      label={t('通知邮箱')}
                      placeholder={t('留空则使用账号绑定的邮箱')}
                      onChange={(val) =>
                        handleFormChange('notificationEmail', val)
                      }
                      prefix={<IconMail />}
                      extraText={t(
                        '设置用于接收额度预警的邮箱地址，不填则使用账号绑定的邮箱',
                      )}
                      showClear
                    />
                  )}

                  {/* Webhook通知设置 */}
                  {notificationSettings.warningType === 'webhook' && (
                    <>
                      <Form.Input
                        field='webhookUrl'
                        label={t('Webhook地址')}
                        placeholder={t(
                          '请输入Webhook地址，例如: https://example.com/webhook',
                        )}
                        onChange={(val) => handleFormChange('webhookUrl', val)}
                        prefix={<IconLink />}
                        extraText={t(
                          '只支持HTTPS，系统将以POST方式发送通知，请确保地址可以接收POST请求',
                        )}
                        showClear
                        rules={[
                          {
                            required:
                              notificationSettings.warningType === 'webhook',
                            message: t('请输入Webhook地址'),
                          },
                          {
                            pattern: /^https:\/\/.+/,
                            message: t('Webhook地址必须以https://开头'),
                          },
                        ]}
                      />

                      <Form.Input
                        field='webhookSecret'
                        label={t('接口凭证')}
                        placeholder={t('请输入密钥')}
                        onChange={(val) =>
                          handleFormChange('webhookSecret', val)
                        }
                        prefix={<IconKey />}
                        extraText={t(
                          '密钥将以Bearer方式添加到请求头中，用于验证webhook请求的合法性',
                        )}
                        showClear
                      />

                      <Form.Slot label={t('Webhook请求结构说明')}>
                        <div>
                          <div
                            style={{ height: '200px', marginBottom: '12px' }}
                          >
                            <CodeViewer
                              content={{
                                type: 'quota_exceed',
                                title: '额度预警通知',
                                content:
                                  '您的额度即将用尽，当前剩余额度为 {{value}}',
                                values: ['$0.99'],
                                timestamp: 1739950503,
                              }}
                              title='webhook'
                              language='json'
                            />
                          </div>
                          <div className='text-xs text-[var(--semi-color-text-2)] leading-relaxed'>
                            <div>
                              <strong>type:</strong>{' '}
                              {t('通知类型 (quota_exceed: 额度预警)')}{' '}
                            </div>
                            <div>
                              <strong>title:</strong> {t('通知标题')}
                            </div>
                            <div>
                              <strong>content:</strong>{' '}
                              {t('通知内容，支持 {{value}} 变量占位符')}
                            </div>
                            <div>
                              <strong>values:</strong>{' '}
                              {t('按顺序替换content中的变量占位符')}
                            </div>
                            <div>
                              <strong>timestamp:</strong> {t('Unix时间戳')}
                            </div>
                          </div>
                        </div>
                      </Form.Slot>
                    </>
                  )}

                  {/* Bark推送设置 */}
                  {notificationSettings.warningType === 'bark' && (
                    <>
                      <Form.Input
                        field='barkUrl'
                        label={t('Bark推送URL')}
                        placeholder={t(
                          '请输入Bark推送URL，例如: https://api.day.app/yourkey/{{title}}/{{content}}',
                        )}
                        onChange={(val) => handleFormChange('barkUrl', val)}
                        prefix={<IconLink />}
                        extraText={t(
                          '支持HTTP和HTTPS，模板变量: {{title}} (通知标题), {{content}} (通知内容)',
                        )}
                        showClear
                        rules={[
                          {
                            required:
                              notificationSettings.warningType === 'bark',
                            message: t('请输入Bark推送URL'),
                          },
                          {
                            pattern: /^https?:\/\/.+/,
                            message: t(
                              'Bark推送URL必须以http://或https://开头',
                            ),
                          },
                        ]}
                      />

                      <div className='mt-3 p-4 bg-[var(--semi-color-fill-0)] rounded-xl'>
                        <div className='text-sm text-[var(--semi-color-text-0)] mb-3'>
                          <strong>{t('模板示例')}</strong>
                        </div>
                        <div className='text-xs text-[var(--semi-color-text-2)] font-mono bg-[var(--semi-color-bg-0)] p-3 rounded-lg shadow-sm mb-4'>
                          https://api.day.app/yourkey/{'{{title}}'}/
                          {'{{content}}'}?sound=alarm&group=quota
                        </div>
                        <div className='text-xs text-[var(--semi-color-text-2)] space-y-2'>
                          <div>
                            • <strong>{'title'}:</strong> {t('通知标题')}
                          </div>
                          <div>
                            • <strong>{'content'}:</strong> {t('通知内容')}
                          </div>
                          <div className='mt-3 pt-3 border-t border-[var(--semi-color-border)]'>
                            <span className='text-[var(--semi-color-text-2)]'>
                              {t('更多参数请参考')}
                            </span>{' '}
                            <a
                              href='https://github.com/Finb/Bark'
                              target='_blank'
                              rel='noopener noreferrer'
                              className='text-[var(--semi-color-primary)] hover:text-[var(--semi-color-primary)] font-medium'
                            >
                              Bark {t('官方文档')}
                            </a>
                          </div>
                        </div>
                      </div>
                    </>
                  )}

                  {/* Gotify推送设置 */}
                  {notificationSettings.warningType === 'gotify' && (
                    <>
                      <Form.Input
                        field='gotifyUrl'
                        label={t('Gotify服务器地址')}
                        placeholder={t(
                          '请输入Gotify服务器地址，例如: https://gotify.example.com',
                        )}
                        onChange={(val) => handleFormChange('gotifyUrl', val)}
                        prefix={<IconLink />}
                        extraText={t(
                          '支持HTTP和HTTPS，填写Gotify服务器的完整URL地址',
                        )}
                        showClear
                        rules={[
                          {
                            required:
                              notificationSettings.warningType === 'gotify',
                            message: t('请输入Gotify服务器地址'),
                          },
                          {
                            pattern: /^https?:\/\/.+/,
                            message: t(
                              'Gotify服务器地址必须以http://或https://开头',
                            ),
                          },
                        ]}
                      />

                      <Form.Input
                        field='gotifyToken'
                        label={t('Gotify应用令牌')}
                        placeholder={t('请输入Gotify应用令牌')}
                        onChange={(val) => handleFormChange('gotifyToken', val)}
                        prefix={<IconKey />}
                        extraText={t(
                          '在Gotify服务器创建应用后获得的令牌，用于发送通知',
                        )}
                        showClear
                        rules={[
                          {
                            required:
                              notificationSettings.warningType === 'gotify',
                            message: t('请输入Gotify应用令牌'),
                          },
                        ]}
                      />

                      <Form.AutoComplete
                        field='gotifyPriority'
                        label={t('消息优先级')}
                        placeholder={t('请选择消息优先级')}
                        data={[
                          { value: 0, label: t('0 - 最低') },
                          { value: 2, label: t('2 - 低') },
                          { value: 5, label: t('5 - 正常（默认）') },
                          { value: 8, label: t('8 - 高') },
                          { value: 10, label: t('10 - 最高') },
                        ]}
                        onChange={(val) =>
                          handleFormChange('gotifyPriority', val)
                        }
                        prefix={<IconBell />}
                        extraText={t('消息优先级，范围0-10，默认为5')}
                        style={{ width: '100%', maxWidth: '300px' }}
                      />

                      <div className='mt-3 p-4 bg-[var(--semi-color-fill-0)] rounded-xl'>
                        <div className='text-sm text-[var(--semi-color-text-0)] mb-3'>
                          <strong>{t('配置说明')}</strong>
                        </div>
                        <div className='text-xs text-[var(--semi-color-text-2)] space-y-2'>
                          <div>
                            1. {t('在Gotify服务器的应用管理中创建新应用')}
                          </div>
                          <div>
                            2.{' '}
                            {t(
                              '复制应用的令牌（Token）并填写到上方的应用令牌字段',
                            )}
                          </div>
                          <div>3. {t('填写Gotify服务器的完整URL地址')}</div>
                          <div className='mt-3 pt-3 border-t border-[var(--semi-color-border)]'>
                            <span className='text-[var(--semi-color-text-2)]'>
                              {t('更多信息请参考')}
                            </span>{' '}
                            <a
                              href='https://gotify.net/'
                              target='_blank'
                              rel='noopener noreferrer'
                              className='text-[var(--semi-color-primary)] hover:text-[var(--semi-color-primary)] font-medium'
                            >
                              Gotify {t('官方文档')}
                            </a>
                          </div>
                        </div>
                      </div>
                    </>
                  )}
                </div>

                <div className='personal-notification-history'>
                  <QuotaNoticeHistory />
                </div>
              </div>
              <div className='personal-footer'>
                <Button
                  type='primary'
                  theme='solid'
                  loading={savingSettingSection === 'notification'}
                  disabled={isSavingAnySetting}
                  onClick={() => handleSaveSection('notification')}
                >
                  {t('保存设置')}
                </Button>
              </div>
            </section>

            <section
              id='personal-section-pricing'
              className='personal-panel personal-section'
            >
              <header className='personal-section-head'>
                <h2 className='personal-heading'>
                  <DollarSign size={18} />
                  {t('价格设置')}
                </h2>
              </header>
              <div className='personal-setting-field'>
                <Form.Switch
                  field='acceptUnsetModelRatioModel'
                  label={t('接受未设置价格模型')}
                  checkedText={t('开')}
                  uncheckedText={t('关')}
                  onChange={(value) =>
                    handleFormChange('acceptUnsetModelRatioModel', value)
                  }
                  extraText={t(
                    '当模型没有设置价格时仍接受调用，仅当您信任该网站时使用，可能会产生高额费用',
                  )}
                />
              </div>
              <div className='personal-footer personal-footer--bounded'>
                <Button
                  type='primary'
                  theme='solid'
                  loading={savingSettingSection === 'pricing'}
                  disabled={isSavingAnySetting}
                  onClick={() => handleSaveSection('pricing')}
                >
                  {t('保存设置')}
                </Button>
              </div>
            </section>

            <section
              id='personal-section-privacy'
              className='personal-panel personal-section'
            >
              <header className='personal-section-head'>
                <h2 className='personal-heading'>
                  <Lock size={18} />
                  {t('隐私设置')}
                </h2>
              </header>
              <div className='personal-setting-field'>
                <Form.Switch
                  field='recordIpLog'
                  label={t('记录请求与错误日志IP')}
                  checkedText={t('开')}
                  uncheckedText={t('关')}
                  onChange={(value) => handleFormChange('recordIpLog', value)}
                  extraText={t(
                    '开启后，仅"消费"和"错误"日志将记录您的客户端IP地址',
                  )}
                />
              </div>
              <div className='personal-footer personal-footer--bounded'>
                <Button
                  type='primary'
                  theme='solid'
                  loading={savingSettingSection === 'privacy'}
                  disabled={isSavingAnySetting}
                  onClick={() => handleSaveSection('privacy')}
                >
                  {t('保存设置')}
                </Button>
              </div>
            </section>
          </>
        )}
      </Form>

      {hasSidebarSettingsPermission() && (
        <section
          id='personal-section-sidebar'
          className='personal-panel personal-section'
        >
          <header className='personal-section-head'>
            <h2 className='personal-heading'>
              <SlidersHorizontal size={18} />
              {t('边栏设置')}
            </h2>
          </header>
          <div className='mb-4'>
            <Typography.Text
              type='secondary'
              size='small'
              style={{
                fontSize: '12px',
                lineHeight: '1.5',
                color: 'var(--semi-color-text-2)',
              }}
            >
              {t('您可以个性化设置侧边栏的要显示功能')}
            </Typography.Text>
          </div>
          {sidebarLoadError && !sidebarConfigLoaded && (
            <div
              className='mb-4 flex items-center justify-between gap-3 rounded-lg border px-4 py-3 text-sm'
              style={{
                borderColor: 'var(--semi-color-danger-light-active)',
                background: 'var(--semi-color-danger-light-default)',
                color: 'var(--semi-color-danger)',
              }}
              role='alert'
            >
              <span>{t('加载失败，请重试')}</span>
              <Button
                size='small'
                onClick={() => setSidebarReloadToken((value) => value + 1)}
              >
                {t('重试')}
              </Button>
            </div>
          )}
          <div className='space-y-6'>
            {sectionConfigs.map((section) => (
              <div key={section.key}>
                <div
                  className='flex justify-between items-center mb-3 p-4 rounded-lg'
                  style={{
                    backgroundColor: 'var(--semi-color-fill-0)',
                    border: '1px solid var(--semi-color-border)',
                  }}
                >
                  <div>
                    <div className='font-semibold text-base text-[var(--semi-color-text-0)] mb-1'>
                      {section.title}
                    </div>
                    {section.description && (
                      <Typography.Text
                        type='secondary'
                        size='small'
                        style={{
                          fontSize: '12px',
                          lineHeight: '1.5',
                          color: 'var(--semi-color-text-2)',
                        }}
                      >
                        {section.description}
                      </Typography.Text>
                    )}
                  </div>
                  <Switch
                    aria-label={section.title}
                    checked={sidebarModulesUser[section.key]?.enabled !== false}
                    onChange={handleSectionChange(section.key)}
                    disabled={!sidebarConfigLoaded || isSavingAnySetting}
                    size='default'
                  />
                </div>

                <div className='personal-sidebar-modules-grid'>
                  {section.modules
                    .filter((module) =>
                      isAllowedByAdmin(section.key, module.key),
                    )
                    .map((module) => (
                      <div
                        key={module.key}
                        className={`personal-item-card ${
                          sidebarModulesUser[section.key]?.enabled !== false
                            ? ''
                            : 'opacity-50'
                        }`}
                      >
                        <div className='flex justify-between items-center h-full'>
                          <div className='flex-1 text-left min-w-0'>
                            <div className='font-semibold text-sm text-[var(--semi-color-text-0)] mb-1'>
                              {module.title}
                            </div>
                            {module.description && (
                              <Typography.Text
                                type='secondary'
                                size='small'
                                className='block'
                                style={{
                                  fontSize: '12px',
                                  lineHeight: '1.5',
                                  color: 'var(--semi-color-text-2)',
                                  marginTop: '4px',
                                }}
                              >
                                {module.description}
                              </Typography.Text>
                            )}
                          </div>
                          <div className='ml-4'>
                            <Switch
                              aria-label={module.title}
                              checked={
                                sidebarModulesUser[section.key]?.[
                                  module.key
                                ] !== false
                              }
                              onChange={handleModuleChange(
                                section.key,
                                module.key,
                              )}
                              size='default'
                              disabled={
                                !sidebarConfigLoaded ||
                                isSavingAnySetting ||
                                sidebarModulesUser[section.key]?.enabled ===
                                  false
                              }
                            />
                          </div>
                        </div>
                      </div>
                    ))}
                </div>
              </div>
            ))}
          </div>
          <div className='personal-footer'>
            <Button
              type='tertiary'
              disabled={!sidebarConfigLoaded || isSavingAnySetting}
              onClick={resetSidebarModules}
              className='!rounded-lg'
            >
              {t('重置为默认')}
            </Button>
            <Button
              type='primary'
              theme='solid'
              onClick={saveSidebarSettings}
              loading={savingSettingSection === 'sidebar'}
              disabled={!sidebarConfigLoaded || isSavingAnySetting}
              className='!rounded-lg'
            >
              {t('保存设置')}
            </Button>
          </div>
        </section>
      )}
    </>
  );
};

export default NotificationSettings;
