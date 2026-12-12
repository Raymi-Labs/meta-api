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
import { REGION_EXAMPLE, type2secretPrompt } from './channelEditorHelpers.js';
import { Banner, Button, Card, Form, Space } from '@douyinfe/semi-ui';
import { CHANNEL_DISPLAY_VENDORS } from '../../../../../helpers/channelCategory';
import CodexOAuthModal from '.././CodexOAuthModal';
import { IconBolt, IconGlobe, IconServer } from '@douyinfe/semi-icons';
import JSONEditor from '../../../../common/ui/JSONEditor';
import ReasoningAdaptationEditor from '.././ReasoningAdaptationEditor';
import { selectFilter } from '../../../../../helpers';

export default function ChannelBasicSection({
  Text,
  batch,
  batchExtra,
  channelId,
  channelOptionList,
  codexCredentialRefreshing,
  codexOAuthModalVisible,
  formApiRef,
  formatJsonField,
  handleChannelOtherSettingsChange,
  handleCodexOAuthGenerated,
  handleInputChange,
  handleOpenIonetDeployment,
  handleRefreshCodexCredential,
  handleShow2FAModal,
  handleVertexUploadChange,
  inputs,
  ionetMetadata,
  isEdit,
  isIonetChannel,
  isIonetLocked,
  isMultiKeyChannel,
  keyMode,
  multiToSingle,
  renderChannelOption,
  setBatch,
  setChannelSearchValue,
  setCodexOAuthModalVisible,
  setInputs,
  setIsEnterpriseAccount,
  setKeyMode,
  setMultiKeyMode,
  setUseManualInput,
  setVertexFileList,
  setVertexKeys,
  t,
  useManualInput,
  vertexFileList,
}) {
  return (
    <Card className='channel-editor-card mb-6'>
      {/* Header: Basic Info */}
      <div className='channel-editor-section-head mb-2'>
        <span className='channel-editor-section-icon'>
          <IconServer size={16} />
        </span>
        <div>
          <Text className='text-lg font-medium'>{t('基本信息')}</Text>
          <div className='channel-editor-section-description'>
            {t('渠道的基本配置信息')}
          </div>
        </div>
      </div>

      {isIonetChannel && (
        <Banner
          type='info'
          closeIcon={null}
          className='mb-4 rounded-xl'
          description={t(
            '此渠道由 IO.NET 自动同步，类型、密钥和 API 地址已锁定。',
          )}
        >
          <Space>
            {ionetMetadata?.deployment_id && (
              <Button
                size='small'
                theme='light'
                type='primary'
                icon={<IconGlobe />}
                onClick={handleOpenIonetDeployment}
              >
                {t('查看关联部署')}
              </Button>
            )}
          </Space>
        </Banner>
      )}

      <Form.Select
        field='type'
        label={t('类型')}
        placeholder={t('请选择渠道类型')}
        rules={[{ required: true, message: t('请选择渠道类型') }]}
        optionList={channelOptionList}
        style={{ width: '100%' }}
        filter={selectFilter}
        autoClearSearchValue={false}
        searchPosition='dropdown'
        onSearch={(value) => setChannelSearchValue(value)}
        renderOptionItem={renderChannelOption}
        onChange={(value) => handleInputChange('type', value)}
        disabled={isIonetLocked}
      />

      <Form.Select
        field='channel_vendor'
        label={t('展示厂商')}
        optionList={[
          { label: t('自动识别'), value: 'auto' },
          { label: t('跟随渠道类型'), value: 'protocol' },
          ...CHANNEL_DISPLAY_VENDORS.map(({ label, value }) => ({
            label: t(label),
            value,
          })),
        ]}
        style={{ width: '100%' }}
        onChange={(value) => handleInputChange('channel_vendor', value)}
        extraText={t(
          '仅当全部模型属于同一已知厂商时才会自动归类，混合模型渠道仍按渠道类型展示。',
        )}
      />

      <ReasoningAdaptationEditor
        catalogLimits={inputs.reasoning_catalog_limits_text ?? '{}'}
        onCatalogLimitsChange={(v) =>
          handleInputChange('reasoning_catalog_limits_text', v)
        }
        mode={inputs.reasoning_adaptation_mode || 'inherit'}
        rules={inputs.reasoning_adaptation_rules || '[]'}
        onModeChange={(value) =>
          handleInputChange('reasoning_adaptation_mode', value)
        }
        onRulesChange={(value) =>
          handleInputChange('reasoning_adaptation_rules', value)
        }
      />

      {inputs.type === 57 && (
        <Banner
          type='warning'
          closeIcon={null}
          className='mb-4 rounded-xl'
          description={t(
            '免责声明：仅限个人使用，请勿分发或共享任何凭证。该渠道存在前置条件与使用门槛，请在充分了解流程与风险后使用，并遵守 OpenAI 的相关条款与政策。相关凭证与配置仅限接入 Codex CLI 使用，不适用于其他客户端、平台或渠道。',
          )}
        />
      )}

      {inputs.type === 20 && (
        <Form.Switch
          field='is_enterprise_account'
          label={t('是否为企业账户')}
          checkedText={t('是')}
          uncheckedText={t('否')}
          onChange={(value) => {
            setIsEnterpriseAccount(value);
            handleInputChange('is_enterprise_account', value);
          }}
          extraText={t(
            '企业账户为特殊返回格式，需要特殊处理，如果非企业账户，请勿勾选',
          )}
          initValue={inputs.is_enterprise_account}
        />
      )}

      <Form.Input
        field='name'
        label={t('名称')}
        placeholder={t('请为渠道命名')}
        rules={[{ required: true, message: t('请为渠道命名') }]}
        showClear
        onChange={(value) => handleInputChange('name', value)}
        autoComplete='new-password'
      />

      {inputs.type === 33 && (
        <>
          <Form.Select
            field='aws_key_type'
            label={t('密钥格式')}
            placeholder={t('请选择密钥格式')}
            optionList={[
              {
                label: 'AccessKey / SecretAccessKey',
                value: 'ak_sk',
              },
              { label: 'API Key', value: 'api_key' },
            ]}
            style={{ width: '100%' }}
            value={inputs.aws_key_type || 'ak_sk'}
            onChange={(value) => {
              handleChannelOtherSettingsChange('aws_key_type', value);
            }}
            extraText={t(
              'AK/SK 模式：使用 AccessKey 和 SecretAccessKey；API Key 模式：使用 API Key',
            )}
          />
        </>
      )}

      {inputs.type === 41 && (
        <Form.Select
          field='vertex_key_type'
          label={t('密钥格式')}
          placeholder={t('请选择密钥格式')}
          optionList={[
            { label: 'JSON', value: 'json' },
            { label: 'API Key', value: 'api_key' },
          ]}
          style={{ width: '100%' }}
          value={inputs.vertex_key_type || 'json'}
          onChange={(value) => {
            // 更新设置中的 vertex_key_type
            handleChannelOtherSettingsChange('vertex_key_type', value);
            // 切换为 api_key 时，关闭批量与手动/文件切换，并清理已选文件
            if (value === 'api_key') {
              setBatch(false);
              setUseManualInput(false);
              setVertexKeys([]);
              setVertexFileList([]);
              if (formApiRef.current) {
                formApiRef.current.setValue('vertex_files', []);
              }
            }
          }}
          extraText={
            inputs.vertex_key_type === 'api_key'
              ? t('API Key 模式下不支持批量创建')
              : t('JSON 模式支持手动输入或上传服务账号 JSON')
          }
        />
      )}
      {inputs.type === 41 && inputs.vertex_key_type === 'api_key' && (
        <Form.Input
          field='vertex_project_id'
          label={t('Vertex 项目 ID（可选）')}
          placeholder='my-project-id'
          value={inputs.vertex_project_id || ''}
          onChange={(value) =>
            handleChannelOtherSettingsChange('vertex_project_id', value)
          }
          extraText={t(
            '填写后使用项目端点；留空沿用 Express 模式。JSON 密钥仍使用凭据中的项目。',
          )}
        />
      )}
      {batch ? (
        inputs.type === 41 && (inputs.vertex_key_type || 'json') === 'json' ? (
          <Form.Upload
            field='vertex_files'
            label={t('密钥文件 (.json)')}
            accept='.json'
            multiple
            draggable
            dragIcon={<IconBolt />}
            dragMainText={t('点击上传文件或拖拽文件到这里')}
            dragSubText={t('仅支持 JSON 文件，支持多文件')}
            style={{ marginTop: 10 }}
            uploadTrigger='custom'
            beforeUpload={() => false}
            onChange={handleVertexUploadChange}
            fileList={vertexFileList}
            rules={
              isEdit
                ? []
                : [
                    {
                      required: true,
                      message: t('请上传密钥文件'),
                    },
                  ]
            }
            extraText={batchExtra}
          />
        ) : (
          <Form.TextArea
            field='key'
            label={t('密钥')}
            placeholder={
              inputs.type === 33
                ? inputs.aws_key_type === 'api_key'
                  ? t('请输入 API Key，一行一个，格式：APIKey|Region')
                  : t(
                      '请输入密钥，一行一个，格式：AccessKey|SecretAccessKey|Region',
                    )
                : t('请输入密钥，一行一个')
            }
            rules={isEdit ? [] : [{ required: true, message: t('请输入密钥') }]}
            autosize
            autoComplete='new-password'
            onChange={(value) => handleInputChange('key', value)}
            disabled={isIonetLocked}
            extraText={
              <div className='flex items-center gap-2 flex-wrap'>
                {isEdit && isMultiKeyChannel && keyMode === 'append' && (
                  <Text type='warning' size='small'>
                    {t('追加模式：新密钥将添加到现有密钥列表的末尾')}
                  </Text>
                )}
                {isEdit && (
                  <Button
                    size='small'
                    type='primary'
                    theme='outline'
                    onClick={handleShow2FAModal}
                  >
                    {t('查看密钥')}
                  </Button>
                )}
                {batchExtra}
              </div>
            }
            showClear
          />
        )
      ) : (
        <>
          {inputs.type === 57 ? (
            <>
              <Form.TextArea
                field='key'
                label={
                  isEdit
                    ? t('密钥（编辑模式下，保存的密钥不会显示）')
                    : t('密钥')
                }
                placeholder={t(
                  '请输入 JSON 格式的 OAuth 凭据，例如：\n{\n  "access_token": "...",\n  "account_id": "..." \n}',
                )}
                rules={
                  isEdit
                    ? []
                    : [
                        {
                          required: true,
                          message: t('请输入密钥'),
                        },
                      ]
                }
                autoComplete='new-password'
                onChange={(value) => handleInputChange('key', value)}
                disabled={isIonetLocked}
                extraText={
                  <div className='flex flex-col gap-2'>
                    <Text type='tertiary' size='small'>
                      {t(
                        '仅支持 JSON 对象，必须包含 access_token 与 account_id',
                      )}
                    </Text>

                    <Space wrap spacing='tight'>
                      <Button
                        size='small'
                        type='primary'
                        theme='outline'
                        onClick={() => setCodexOAuthModalVisible(true)}
                        disabled={isIonetLocked}
                      >
                        {t('Codex 授权')}
                      </Button>
                      {isEdit && (
                        <Button
                          size='small'
                          type='primary'
                          theme='outline'
                          onClick={handleRefreshCodexCredential}
                          loading={codexCredentialRefreshing}
                          disabled={isIonetLocked}
                        >
                          {t('刷新凭证')}
                        </Button>
                      )}
                      <Button
                        size='small'
                        type='primary'
                        theme='outline'
                        onClick={() => formatJsonField('key')}
                        disabled={isIonetLocked}
                      >
                        {t('格式化')}
                      </Button>
                      {isEdit && (
                        <Button
                          size='small'
                          type='primary'
                          theme='outline'
                          onClick={handleShow2FAModal}
                          disabled={isIonetLocked}
                        >
                          {t('查看密钥')}
                        </Button>
                      )}
                      {batchExtra}
                    </Space>
                  </div>
                }
                autosize
                showClear
              />

              <CodexOAuthModal
                visible={codexOAuthModalVisible}
                onCancel={() => setCodexOAuthModalVisible(false)}
                onSuccess={handleCodexOAuthGenerated}
              />
            </>
          ) : inputs.type === 41 &&
            (inputs.vertex_key_type || 'json') === 'json' ? (
            <>
              {!batch && (
                <div className='flex items-center justify-between mb-3'>
                  <Text className='text-sm font-medium'>
                    {t('密钥输入方式')}
                  </Text>
                  <Space>
                    <Button
                      size='small'
                      type={!useManualInput ? 'primary' : 'tertiary'}
                      onClick={() => {
                        setUseManualInput(false);
                        // 切换到文件上传模式时清空手动输入的密钥
                        if (formApiRef.current) {
                          formApiRef.current.setValue('key', '');
                        }
                        handleInputChange('key', '');
                      }}
                    >
                      {t('文件上传')}
                    </Button>
                    <Button
                      size='small'
                      type={useManualInput ? 'primary' : 'tertiary'}
                      onClick={() => {
                        setUseManualInput(true);
                        // 切换到手动输入模式时清空文件上传相关状态
                        setVertexKeys([]);
                        setVertexFileList([]);
                        if (formApiRef.current) {
                          formApiRef.current.setValue('vertex_files', []);
                        }
                        setInputs((prev) => ({
                          ...prev,
                          vertex_files: [],
                        }));
                      }}
                    >
                      {t('手动输入')}
                    </Button>
                  </Space>
                </div>
              )}

              {batch && (
                <Banner
                  type='info'
                  description={t(
                    '批量创建模式下仅支持文件上传，不支持手动输入',
                  )}
                  className='!rounded-lg mb-3'
                />
              )}

              {useManualInput && !batch ? (
                <Form.TextArea
                  field='key'
                  label={
                    isEdit
                      ? t('密钥（编辑模式下，保存的密钥不会显示）')
                      : t('密钥')
                  }
                  placeholder={t(
                    '请输入 JSON 格式的密钥内容，例如：\n{\n  "type": "service_account",\n  "project_id": "your-project-id",\n  "private_key_id": "...",\n  "private_key": "...",\n  "client_email": "...",\n  "client_id": "...",\n  "auth_uri": "...",\n  "token_uri": "...",\n  "auth_provider_x509_cert_url": "...",\n  "client_x509_cert_url": "..."\n}',
                  )}
                  rules={
                    isEdit
                      ? []
                      : [
                          {
                            required: true,
                            message: t('请输入密钥'),
                          },
                        ]
                  }
                  autoComplete='new-password'
                  onChange={(value) => handleInputChange('key', value)}
                  extraText={
                    <div className='flex items-center gap-2'>
                      <Text type='tertiary' size='small'>
                        {t('请输入完整的 JSON 格式密钥内容')}
                      </Text>
                      {isEdit && isMultiKeyChannel && keyMode === 'append' && (
                        <Text type='warning' size='small'>
                          {t('追加模式：新密钥将添加到现有密钥列表的末尾')}
                        </Text>
                      )}
                      {isEdit && (
                        <Button
                          size='small'
                          type='primary'
                          theme='outline'
                          onClick={handleShow2FAModal}
                        >
                          {t('查看密钥')}
                        </Button>
                      )}
                      {batchExtra}
                    </div>
                  }
                  autosize
                  showClear
                />
              ) : (
                <Form.Upload
                  field='vertex_files'
                  label={t('密钥文件 (.json)')}
                  accept='.json'
                  draggable
                  dragIcon={<IconBolt />}
                  dragMainText={t('点击上传文件或拖拽文件到这里')}
                  dragSubText={t('仅支持 JSON 文件')}
                  style={{ marginTop: 10 }}
                  uploadTrigger='custom'
                  beforeUpload={() => false}
                  onChange={handleVertexUploadChange}
                  fileList={vertexFileList}
                  rules={
                    isEdit
                      ? []
                      : [
                          {
                            required: true,
                            message: t('请上传密钥文件'),
                          },
                        ]
                  }
                  extraText={batchExtra}
                />
              )}
            </>
          ) : (
            <Form.Input
              field='key'
              label={
                isEdit ? t('密钥（编辑模式下，保存的密钥不会显示）') : t('密钥')
              }
              placeholder={
                inputs.type === 33
                  ? inputs.aws_key_type === 'api_key'
                    ? t('请输入 API Key，格式：APIKey|Region')
                    : t('按照如下格式输入：AccessKey|SecretAccessKey|Region')
                  : t(type2secretPrompt(inputs.type))
              }
              rules={
                isEdit ? [] : [{ required: true, message: t('请输入密钥') }]
              }
              autoComplete='new-password'
              onChange={(value) => handleInputChange('key', value)}
              extraText={
                <div className='flex items-center gap-2'>
                  {isEdit && isMultiKeyChannel && keyMode === 'append' && (
                    <Text type='warning' size='small'>
                      {t('追加模式：新密钥将添加到现有密钥列表的末尾')}
                    </Text>
                  )}
                  {isEdit && (
                    <Button
                      size='small'
                      type='primary'
                      theme='outline'
                      onClick={handleShow2FAModal}
                    >
                      {t('查看密钥')}
                    </Button>
                  )}
                  {batchExtra}
                </div>
              }
              showClear
            />
          )}
        </>
      )}

      {isEdit && isMultiKeyChannel && (
        <Form.Select
          field='key_mode'
          label={t('密钥更新模式')}
          placeholder={t('请选择密钥更新模式')}
          optionList={[
            { label: t('追加到现有密钥'), value: 'append' },
            { label: t('覆盖现有密钥'), value: 'replace' },
          ]}
          style={{ width: '100%' }}
          value={keyMode}
          onChange={(value) => setKeyMode(value)}
          extraText={
            <Text type='tertiary' size='small'>
              {keyMode === 'replace'
                ? t('覆盖模式：将完全替换现有的所有密钥')
                : t('追加模式：将新密钥添加到现有密钥列表末尾')}
            </Text>
          }
        />
      )}
      {batch && multiToSingle && (
        <>
          <Form.Select
            field='multi_key_mode'
            label={t('密钥聚合模式')}
            placeholder={t('请选择多密钥使用策略')}
            optionList={[
              { label: t('随机'), value: 'random' },
              { label: t('轮询'), value: 'polling' },
            ]}
            style={{ width: '100%' }}
            value={inputs.multi_key_mode || 'random'}
            onChange={(value) => {
              setMultiKeyMode(value);
              handleInputChange('multi_key_mode', value);
            }}
          />
          {inputs.multi_key_mode === 'polling' && (
            <Banner
              type='warning'
              description={t(
                '轮询模式必须搭配Redis和内存缓存功能使用，否则性能将大幅降低，并且无法实现轮询功能',
              )}
              className='!rounded-lg mt-2'
            />
          )}
        </>
      )}

      {inputs.type === 18 && (
        <Form.Input
          field='other'
          label={t('模型版本')}
          placeholder={
            '请输入星火大模型版本，注意是接口地址中的版本号，例如：v2.1'
          }
          onChange={(value) => handleInputChange('other', value)}
          showClear
        />
      )}

      {inputs.type === 41 && (
        <JSONEditor
          key={`region-${isEdit ? channelId : 'new'}`}
          field='other'
          label={t('部署地区')}
          placeholder={t(
            '请输入部署地区，例如：us-central1\n支持使用模型映射格式\n{\n    "default": "us-central1",\n    "claude-3-5-sonnet-20240620": "europe-west1"\n}',
          )}
          value={inputs.other || ''}
          onChange={(value) => handleInputChange('other', value)}
          rules={[{ required: true, message: t('请填写部署地区') }]}
          template={REGION_EXAMPLE}
          templateLabel={t('填入模板')}
          editorType='region'
          formApi={formApiRef.current}
          extraText={t('设置默认地区和特定模型的专用地区')}
        />
      )}

      {inputs.type === 21 && (
        <Form.Input
          field='other'
          label={t('知识库 ID')}
          placeholder={'请输入知识库 ID，例如：123456'}
          onChange={(value) => handleInputChange('other', value)}
          showClear
        />
      )}

      {inputs.type === 39 && (
        <Form.Input
          field='other'
          label='Account ID'
          placeholder={'请输入Account ID，例如：d6b5da8hk1awo8nap34ube6gh'}
          onChange={(value) => handleInputChange('other', value)}
          showClear
        />
      )}

      {inputs.type === 49 && (
        <Form.Input
          field='other'
          label={t('智能体ID')}
          placeholder={'请输入智能体ID，例如：7342866812345'}
          onChange={(value) => handleInputChange('other', value)}
          showClear
        />
      )}

      {inputs.type === 1 && (
        <Form.Input
          field='openai_organization'
          label={t('组织')}
          placeholder={t('请输入组织org-xxx')}
          showClear
          helpText={t('组织，不填则为默认组织')}
          onChange={(value) => handleInputChange('openai_organization', value)}
        />
      )}
    </Card>
  );
}
