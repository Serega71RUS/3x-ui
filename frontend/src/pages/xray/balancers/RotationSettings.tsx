import { useState } from 'react';
import {
  Button,
  Card,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Switch,
  Typography,
  message,
} from 'antd';
import { useTranslation } from 'react-i18next';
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
}
type Policy = ExportFields & Pool & { additional?: Pool[] | null };
type Fields = ExportFields & { pools: Pool[] };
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
  const [busy, setBusy] = useState(false);
  const [canRotate, setCanRotate] = useState(false);
  const pools = Form.useWatch('pools', form) ?? [];
  const label = (key: string) => t('pages.xray.rotation.' + key);

  async function show() {
    setBusy(true);
    try {
      const result = await HttpUtil.get<Policy>(endpoint);
      if (!result.success || !result.obj) return;
      const { exportInbound, exportEmail, additional, ...first } = result.obj;
      form.setFieldsValue({
        exportInbound: exportInbound || undefined,
        exportEmail,
        pools: [first, ...(additional ?? [])],
      });
      setCanRotate(true);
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
      const settings = {
        ...first,
        additional,
        exportInbound: values.exportInbound || 0,
        exportEmail: values.exportEmail?.trim() || '',
      };
      const result = await HttpUtil.post(endpoint, { settings: JSON.stringify(settings) });
      if (result.success) {
        setCanRotate(true);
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
            <Button type="primary" loading={busy} onClick={() => form.submit()}>
              {label('save')}
            </Button>
          </Space>
        }
      >
        <Form
          form={form}
          layout="vertical"
          disabled={busy}
          onFinish={save}
          onValuesChange={() => setCanRotate(false)}
        >
          <Typography.Paragraph type="secondary">{label('exportHint')}</Typography.Paragraph>
          <Space wrap align="start">
            <Form.Item name="exportInbound" label={label('inbound')}>
              <InputNumber min={1} precision={0} />
            </Form.Item>
            <Form.Item name="exportEmail" label={label('client')}>
              <Input autoComplete="off" maxLength={254} />
            </Form.Item>
          </Space>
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
