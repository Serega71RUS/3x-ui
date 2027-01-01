import { useState } from 'react';
import {
  Button,
  Card,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Segmented,
  Space,
  Switch,
  Typography,
  message,
} from 'antd';
import { useTranslation } from 'react-i18next';
import RotationDashboard from './RotationDashboard';
import { HttpUtil } from '@/utils';

interface Pool {
  enabled: boolean;
  balancer: string;
  minutes: number;
  probeURL: string;
}

interface ExportFields {
  exportInbound: number;
  exportEmail: string;
  exportAllSNI?: boolean;
}
interface ExportRule {
  inbound: number;
  email: string;
  allSNI?: boolean;
  enabled: boolean;
}
interface ExportOption {
  id: number;
  remark: string;
  count: number;
  clients: string[];
}
type Policy = ExportFields &
  Pool & { additional?: Pool[] | null; additionalExports?: ExportRule[] | null };
type Fields = { rules: ExportRule[]; pools: Pool[] };
const endpoint = '/panel/api/xray/rotation';

export default function RotationSettings({
  tags,
  refresh,
}: {
  tags: string[];
  refresh: () => Promise<void>;
}) {
  const { t } = useTranslation();
  const [form] = Form.useForm<Fields>();
  const [toast, holder] = message.useMessage();
  const [open, setOpen] = useState(false);
  const [monitor, setMonitor] = useState(false);
  const [savedTags, setSavedTags] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [canRotate, setCanRotate] = useState(false);
  const [options, setOptions] = useState<ExportOption[]>([]);
  const rules = Form.useWatch('rules', form) ?? [];
  const pools = Form.useWatch('pools', form) ?? [];
  const label = (key: string) => t('pages.xray.rotation.' + key);

  async function show() {
    setBusy(true);
    try {
      const result = await HttpUtil.get<Policy>(endpoint);
      if (!result.success || !result.obj) return;
      const { exportInbound, exportEmail, exportAllSNI, additionalExports, additional, ...first } =
        result.obj;
      const choices = await HttpUtil.get<ExportOption[]>(endpoint + '/exports');
      setOptions(choices.success && Array.isArray(choices.obj) ? choices.obj : []);
      const legacy = exportInbound
        ? [{ inbound: exportInbound, email: exportEmail, enabled: true, allSNI: exportAllSNI }]
        : [];
      form.setFieldsValue({
        rules: [...legacy, ...(additionalExports ?? [])],
        pools: [first, ...(additional ?? [])],
      });
      setCanRotate(true);
      setMonitor(false);
      setSavedTags([first, ...(additional ?? [])].map((p) => p.balancer).filter(Boolean));
      setOpen(true);
    } finally {
      setBusy(false);
    }
  }

  async function save(values: Fields) {
    setBusy(true);
    try {
      const [first, ...additional] = values.pools.map((p) => ({
        ...p,
        balancer: p.balancer || '',
        probeURL: p.probeURL?.trim() || '',
      }));
      // Only put an enabled first row into the legacy fields. Older panels
      // ignore extra rows, so a downgrade cannot activate a disabled rule.
      const rules = values.rules ?? [];
      const primary = rules[0]?.enabled ? rules[0] : undefined;
      const settings = {
        ...first,
        additional,
        exportInbound: primary?.inbound ?? 0,
        exportEmail: primary?.email ?? '',
        exportAllSNI: primary?.allSNI ?? false,
        additionalExports: primary ? rules.slice(1) : rules,
      };
      const result = await HttpUtil.post(endpoint, { settings: JSON.stringify(settings) });
      if (result.success) {
        setCanRotate(true);
        setSavedTags([first, ...additional].map((p) => p.balancer).filter(Boolean));
        toast.success(label('saved'));
      }
    } finally {
      setBusy(false);
    }
  }

  async function rotate(balancer: string) {
    setBusy(true);
    try {
      const result = await HttpUtil.post(endpoint + '/now', { balancer }, { timeout: 60000 });
      if (result.success) {
        toast.success(label('rotated'));
        await refresh();
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      {holder}
      <Button onClick={show} loading={busy && !open}>
        {label('title')}
      </Button>
      <Modal
        width={monitor ? 1180 : 580}
        title={label('title')}
        open={open}
        forceRender
        onCancel={() => setOpen(false)}
        closable={!busy}
        keyboard={!busy}
        mask={{ closable: !busy }}
        footer={
          <Space wrap>
            <Button onClick={() => setOpen(false)} disabled={busy}>
              {label('close')}
            </Button>
            {!monitor && (
              <Button type="primary" loading={busy} onClick={() => form.submit()}>
                {label('save')}
              </Button>
            )}
          </Space>
        }
      >
        <Segmented
          block
          style={{ marginBottom: 16 }}
          disabled={busy}
          value={monitor ? 'status' : 'settings'}
          onChange={(v) => setMonitor(v === 'status')}
          options={[
            { value: 'settings', label: label('settings') },
            { value: 'status', label: label('dashboard') },
          ]}
        />
        {open && monitor && <RotationDashboard tags={savedTags} />}
        <Form
          style={{ display: monitor ? 'none' : undefined }}
          form={form}
          layout="vertical"
          disabled={busy}
          onFinish={save}
          onValuesChange={() => setCanRotate(false)}
        >
          <Typography.Paragraph type="secondary">{label('exportHint')}</Typography.Paragraph>
          <Form.List name="rules">
            {(fields, { add, remove }) => (
              <Space orientation="vertical" style={{ width: '100%', marginBottom: 16 }}>
                {fields.map(({ key, name }) => {
                  const selected = options.find((o) => o.id === rules[name]?.inbound);
                  const taken = new Set(
                    rules
                      .filter((r, i) => i !== name && r?.inbound === selected?.id)
                      .map((r) => r?.email),
                  );
                  return (
                    <Card
                      key={key}
                      size="small"
                      title={label('exportTitle') + ' ' + (name + 1)}
                      extra={
                        <Button type="link" danger onClick={() => remove(name)}>
                          {label('remove')}
                        </Button>
                      }
                    >
                      <Form.Item
                        name={[name, 'inbound']}
                        label={label('inbound')}
                        rules={[{ required: true }]}
                      >
                        <Select
                          showSearch={{ optionFilterProp: 'label' }}
                          options={options.map((o) => ({
                            value: o.id,
                            label: '#' + o.id + ' · ' + o.remark + ' · ' + o.count + ' SNI',
                          }))}
                          onChange={() => form.setFieldValue(['rules', name, 'email'], undefined)}
                        />
                      </Form.Item>
                      <Form.Item
                        name={[name, 'email']}
                        label={label('client')}
                        rules={[{ required: true }]}
                      >
                        <Select
                          showSearch
                          disabled={busy || !selected}
                          options={(selected?.clients ?? []).map((email) => ({
                            value: email,
                            label: email,
                            disabled: taken.has(email),
                          }))}
                        />
                      </Form.Item>
                      <Form.Item
                        name={[name, 'enabled']}
                        label={label('exportEnabled')}
                        valuePropName="checked"
                        style={{ marginBottom: 0 }}
                      >
                        <Switch />
                      </Form.Item>
                      <Form.Item
                        name={[name, 'allSNI']}
                        label={label('allSNI')}
                        valuePropName="checked"
                        style={{ marginBottom: 0 }}
                        extra={
                          selected
                            ? `${label('variants')} ${rules[name]?.allSNI ? selected.count : Math.min(3, selected.count)} / ${selected.count}`
                            : undefined
                        }
                      >
                        <Switch />
                      </Form.Item>
                    </Card>
                  );
                })}
                <Button
                  block
                  type="dashed"
                  disabled={!options.some((o) => o.clients.length > 0)}
                  onClick={() => add({ enabled: true })}
                >
                  {label('addExport')}
                </Button>
                {!options.some((o) => o.clients.length > 0) && (
                  <Typography.Text type="secondary">{label('noExports')}</Typography.Text>
                )}
              </Space>
            )}
          </Form.List>
          <Typography.Paragraph type="secondary">{label('hint')}</Typography.Paragraph>
          <Form.List name="pools">
            {(fields, { add, remove }) => (
              <Space orientation="vertical" style={{ width: '100%' }}>
                {fields.map(({ key, name }) => {
                  const pool = pools[name];
                  const enabled = !!pool?.enabled;
                  const taken = new Set(pools.filter((_, i) => i !== name).map((p) => p?.balancer));
                  return (
                    <Card
                      key={key}
                      size="small"
                      title={pool?.balancer || label('tag')}
                      extra={
                        name > 0 ? (
                          <Button danger type="link" onClick={() => remove(name)}>
                            {label('remove')}
                          </Button>
                        ) : null
                      }
                    >
                      <Form.Item
                        name={[name, 'enabled']}
                        label={label('enable')}
                        valuePropName="checked"
                      >
                        <Switch />
                      </Form.Item>
                      <Form.Item
                        name={[name, 'balancer']}
                        label={label('tag')}
                        rules={[{ required: enabled || name > 0 }]}
                      >
                        <Select
                          options={tags.map((value) => ({
                            value,
                            label: value,
                            disabled: taken.has(value),
                          }))}
                          allowClear
                        />
                      </Form.Item>
                      <Form.Item
                        name={[name, 'minutes']}
                        label={label('minutes')}
                        rules={[{ required: true }]}
                      >
                        <InputNumber min={1} max={1440} precision={0} />
                      </Form.Item>
                      <Form.Item
                        name={[name, 'probeURL']}
                        label={label('probe')}
                        rules={[{ required: enabled }]}
                      >
                        <Input placeholder="https://example.org/health" autoComplete="off" />
                      </Form.Item>
                      <Button
                        disabled={!enabled || !canRotate || busy || !pool?.balancer}
                        onClick={() => rotate(pool.balancer)}
                      >
                        {label('now')}
                      </Button>
                    </Card>
                  );
                })}
                <Button
                  block
                  type="dashed"
                  disabled={fields.length >= tags.length}
                  onClick={() =>
                    add({
                      enabled: false,
                      minutes: 30,
                      probeURL: '',
                      balancer: tags.find((t) => !pools.some((p) => p?.balancer === t)),
                    })
                  }
                >
                  {label('add')}
                </Button>
              </Space>
            )}
          </Form.List>
        </Form>
      </Modal>
    </>
  );
}
