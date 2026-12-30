import { useState } from 'react';
import {
  Button,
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

interface Policy {
  exportInbound: number;
  exportEmail: string;
  enabled: boolean;
  balancer: string;
  minutes: number;
  probeURL: string;
}

const endpoint = '/panel/api/xray/rotation';

export default function RotationSettings({
  tags,
  refresh,
}: {
  tags: string[];
  refresh: () => Promise<void>;
}) {
  const { t } = useTranslation();
  const [form] = Form.useForm<Policy>();
  const [toast, holder] = message.useMessage();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [canRotate, setCanRotate] = useState(false);
  const enabled = Form.useWatch('enabled', form);
  const label = (key: string) => t('pages.xray.rotation.' + key);

  async function show() {
    setBusy(true);
    try {
      const result = await HttpUtil.get<Policy>(endpoint);
      if (!result.success || !result.obj) return;
      const policy = result.obj;
      form.setFieldsValue({ ...policy, exportInbound: policy.exportInbound || undefined });
      setCanRotate(policy.enabled);
      setOpen(true);
    } finally {
      setBusy(false);
    }
  }

  async function save(values: Policy) {
    setBusy(true);
    try {
      const settings = {
        ...values,
        exportInbound: values.exportInbound || 0,
        exportEmail: values.exportEmail?.trim() || '',
        balancer: values.balancer || '',
        probeURL: values.probeURL?.trim() || '',
      };
      const result = await HttpUtil.post(endpoint, { settings: JSON.stringify(settings) });
      if (result.success) {
        setCanRotate(settings.enabled);
        toast.success(label('saved'));
      }
    } finally {
      setBusy(false);
    }
  }

  async function rotate() {
    setBusy(true);
    try {
      const result = await HttpUtil.post(endpoint + '/now', {}, { timeout: 60000 });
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
            <Button onClick={rotate} disabled={!canRotate || busy}>
              {label('now')}
            </Button>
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
          <Form.Item name="enabled" label={label('enable')} valuePropName="checked">
            <Switch />
          </Form.Item>
          <Typography.Paragraph type="secondary">{label('hint')}</Typography.Paragraph>
          <Form.Item name="balancer" label={label('tag')} rules={[{ required: !!enabled }]}>
            <Select options={tags.map((value) => ({ value, label: value }))} allowClear />
          </Form.Item>
          <Form.Item name="minutes" label={label('minutes')} rules={[{ required: true }]}>
            <InputNumber min={1} max={1440} precision={0} />
          </Form.Item>
          <Form.Item name="probeURL" label={label('probe')} rules={[{ required: !!enabled }]}>
            <Input placeholder="https://example.org/health" autoComplete="off" />
          </Form.Item>
        </Form>
      </Modal>
    </>
  );
}
