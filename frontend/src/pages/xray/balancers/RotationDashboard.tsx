import { useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  Col,
  Empty,
  Input,
  Row,
  Segmented,
  Select,
  Tooltip,
  Space,
  Spin,
  Statistic,
  Table,
  Tabs,
  Tag,
  Typography,
  theme,
} from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useTranslation } from 'react-i18next';
import { HttpUtil, SizeFormatter } from '@/utils';

type Probe = { tag: string; sni: string; ok: boolean; at: number; duration: number };
type Route = {
  tag: string;
  sni: string;
  shortId: string;
  excluded: boolean;
  dayUp: number | null;
  dayDown: number | null;
  since: number;
  lastUsed: number;
  up: number | null;
  down: number | null;
  probe?: Probe;
};
type Attempt = {
  at: number;
  manual: boolean;
  checkOnly?: boolean;
  from: string;
  to: string;
  error?: string;
  probes: Probe[] | null;
};
interface Snapshot {
  enabled: boolean;
  minutes: number;
  running: boolean;
  current: string;
  next: number;
  last: number;
  updated: number;
  successes: number;
  failures: number;
  live: boolean;
  routes: Route[];
  events: Attempt[];
}

function stamp(ms: number) {
  return ms
    ? new Date(ms).toLocaleString(undefined, {
        month: 'short',
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
      })
    : '—';
}
function bytes(n: number | null) {
  return n == null ? '—' : SizeFormatter.sizeFormat(n);
}

export default function RotationDashboard({ tags }: { tags: string[] }) {
  const { t } = useTranslation();
  const label = (key: string) => t('pages.xray.rotation.' + key);
  const [tag, setTag] = useState(tags[0]);
  if (!tags.length) return <Empty description={label('noPools')} />;
  return (
    <>
      <Select
        aria-label={label('tag')}
        style={{ width: '100%', marginBottom: 16 }}
        value={tag}
        onChange={setTag}
        options={tags.map((value) => ({ value, label: value }))}
      />
      <BalancerStatus key={tag} tag={tag} />
    </>
  );
}

function BalancerStatus({ tag }: { tag: string }) {
  const { t } = useTranslation();
  const label = (key: string) => t('pages.xray.rotation.' + key);
  const { token } = theme.useToken();
  const [data, setData] = useState<Snapshot>();
  const [failed, setFailed] = useState(false);
  const [query, setQuery] = useState('');
  const [daily, setDaily] = useState(false);
  const [filter, setFilter] = useState('all');
  const [busy, setBusy] = useState('');
  const [actionError, setActionError] = useState('');
  const [refresh, setRefresh] = useState(0);
  useEffect(() => {
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    const load = async () => {
      try {
        if (document.visibilityState !== 'hidden') {
          const res = await HttpUtil.get<Snapshot>(
            '/panel/api/xray/rotation/status',
            { balancer: tag },
            { silent: true, timeout: 15000 },
          );
          if (stopped) return;
          if (res.success && res.obj) {
            setData(res.obj);
            setFailed(false);
          } else {
            setData(undefined);
            setFailed(true);
          }
        }
      } catch {
        if (!stopped) {
          setData(undefined);
          setFailed(true);
        }
      } finally {
        if (!stopped) timer = setTimeout(load, 15000);
      }
    };
    void load();
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [tag, refresh]);

  const reload = (
    <Button
      size="small"
      icon={<ReloadOutlined aria-hidden="true" />}
      onClick={() => setRefresh((v) => v + 1)}
    >
      {label('reload')}
    </Button>
  );
  if (!data)
    return failed ? <Alert type="warning" title={label('readFailed')} action={reload} /> : <Spin />;
  const active = data.routes.find((r) => r.tag === data.current);
  const eligible = data.routes.filter((r) => !r.excluded).length;
  const action = async (r: Route, op: 'check' | 'exclude' | 'include') => {
    if (busy) return;
    setBusy(r.tag + op);
    setActionError('');
    try {
      const result = await HttpUtil.post(
        '/panel/api/xray/rotation/route',
        { balancer: tag, tag: r.tag, sni: r.sni, action: op },
        { timeout: 60000, silent: true },
      );
      if (!result.success) setActionError(result.msg || label('actionFailed'));
    } catch {
      setActionError(label('actionFailed'));
    } finally {
      setBusy('');
      setRefresh((v) => v + 1);
    }
  };
  const rows = data.routes.filter(
    (r) =>
      (filter === 'all' ||
        (filter === 'excluded' && r.excluded) ||
        (filter === 'failed' && r.probe?.ok === false) ||
        (filter === 'untested' && !r.probe)) &&
      (r.tag + ' ' + r.sni + ' ' + r.shortId).toLowerCase().includes(query.trim().toLowerCase()),
  );
  const probeTag = (p?: Probe) =>
    !p ? (
      <Tag>{label('untested')}</Tag>
    ) : (
      <Tag color={p.ok ? 'success' : 'error'}>
        {label(p.ok ? 'passed' : 'failed')} · {p.duration} ms
      </Tag>
    );
  return (
    <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
      <Space wrap>
        <Tag color={data.enabled ? 'processing' : 'default'}>
          {label(data.running ? 'checking' : data.enabled ? 'scheduled' : 'paused')}
        </Tag>
        <Typography.Text type="secondary">
          {label('updated')} {stamp(data.updated)}
        </Typography.Text>
        {reload}
        <Tag>
          {label('eligible')} {eligible}/{data.routes.length}
        </Tag>
        {data.enabled && data.minutes && (
          <Tag>
            {data.minutes} {label('minuteUnit')}
          </Tag>
        )}
      </Space>
      {!data.live && <Alert showIcon type="warning" title={label('unavailable')} />}
      {data.live && (
        <Card
          size="small"
          style={{ background: token.colorPrimaryBg, borderColor: token.colorPrimaryBorder }}
        >
          <Typography.Text type="secondary">{label('activeSni')}</Typography.Text>
          <div style={{ fontWeight: 600, fontSize: 20, overflowWrap: 'anywhere' }}>
            {active?.sni || (data.current ? label('outside') : label('automatic'))}
          </div>
          <Space wrap>
            <Typography.Text code>{data.current || '—'}</Typography.Text>
            {active && (
              <Typography.Text>
                ShortID <Typography.Text code>{active.shortId || '—'}</Typography.Text>
              </Typography.Text>
            )}
          </Space>
        </Card>
      )}
      {actionError && (
        <Alert type="error" title={actionError} closable onClose={() => setActionError('')} />
      )}
      {active?.excluded && <Alert type="warning" title={label('pendingExit')} />}
      <Row gutter={[12, 12]}>
        {[
          [label('last'), stamp(data.last)],
          [label('next'), data.enabled ? stamp(data.next) : '—'],
          [label('successes'), String(data.successes)],
          [label('failures'), String(data.failures)],
        ].map(([title, value], i) => (
          <Col xs={12} md={6} key={title}>
            <Statistic
              title={title}
              value={value}
              formatter={() => value}
              styles={{
                content: {
                  fontSize: i < 2 ? 14 : 21,
                  color: i === 3 && data.failures ? token.colorError : undefined,
                },
              }}
            />
          </Col>
        ))}
      </Row>
      <Typography.Text type="secondary">{label('scope')}</Typography.Text>
      <Tabs
        items={[
          {
            key: 'routes',
            label: label('routes') + ' (' + data.routes.length + ')',
            children: (
              <>
                <Space wrap style={{ marginBottom: 12 }}>
                  <Input.Search
                    aria-label={label('search')}
                    allowClear
                    placeholder={label('search')}
                    onChange={(e) => setQuery(e.target.value)}
                    style={{ width: 260 }}
                  />
                  <Select
                    aria-label={label('filter')}
                    value={filter}
                    onChange={setFilter}
                    style={{ width: 178 }}
                    options={['all', 'failed', 'untested', 'excluded'].map((value) => ({
                      value,
                      label: label(value),
                    }))}
                  />
                  <Segmented
                    value={daily ? 'day' : 'total'}
                    onChange={(v) => setDaily(v === 'day')}
                    options={['total', 'day'].map((value) => ({ value, label: label(value) }))}
                  />
                </Space>
                <Table<Route>
                  size="small"
                  dataSource={rows}
                  rowKey="tag"
                  pagination={{
                    defaultPageSize: 10,
                    showSizeChanger: true,
                    pageSizeOptions: [10, 25, 50, 100],
                  }}
                  scroll={{ x: 1010 }}
                  columns={[
                    {
                      title: 'SNI / ShortID',
                      render: (_, r) => (
                        <div>
                          <Space wrap>
                            {r.tag === data.current && <Tag color="green">{label('selected')}</Tag>}
                            {r.excluded && <Tag>{label('excluded')}</Tag>}
                            <strong style={{ overflowWrap: 'anywhere' }}>{r.sni}</strong>
                          </Space>
                          <div>
                            <Typography.Text type="secondary">
                              {r.tag} · {r.shortId || '—'}
                            </Typography.Text>
                          </div>
                        </div>
                      ),
                    },
                    {
                      title: label('probeResult'),
                      render: (_, r) => (
                        <>
                          {probeTag(r.probe)}
                          <div>{stamp(r.probe?.at ?? 0)}</div>
                        </>
                      ),
                    },
                    {
                      title: label('lastUsed'),
                      render: (_, r) => (
                        <Tooltip
                          title={r.since ? label('since') + ' ' + stamp(r.since) : undefined}
                        >
                          {stamp(r.lastUsed)}
                        </Tooltip>
                      ),
                      sorter: (a, b) => (a.lastUsed || 0) - (b.lastUsed || 0),
                    },
                    {
                      title: label('down'),
                      align: 'right',
                      dataIndex: daily ? 'dayDown' : 'down',
                      render: bytes,
                      sorter: (a, b) =>
                        ((daily ? a.dayDown : a.down) ?? -1) - ((daily ? b.dayDown : b.down) ?? -1),
                    },
                    {
                      title: label('up'),
                      align: 'right',
                      dataIndex: daily ? 'dayUp' : 'up',
                      render: bytes,
                      sorter: (a, b) =>
                        ((daily ? a.dayUp : a.up) ?? -1) - ((daily ? b.dayUp : b.up) ?? -1),
                    },
                    {
                      title: label('actions'),
                      render: (_, r) => (
                        <Space orientation="vertical" size={2}>
                          <Button
                            size="small"
                            loading={busy === r.tag + 'check'}
                            disabled={!!busy}
                            onClick={() => void action(r, 'check')}
                          >
                            {label('check')}
                          </Button>
                          <Tooltip
                            title={
                              !r.excluded && eligible <= 2
                                ? label('minimum')
                                : label('exclusionHint')
                            }
                          >
                            <span>
                              <Button
                                type="link"
                                size="small"
                                disabled={!!busy || (!r.excluded && eligible <= 2)}
                                onClick={() => void action(r, r.excluded ? 'include' : 'exclude')}
                              >
                                {label(r.excluded ? 'include' : 'exclude')}
                              </Button>
                            </span>
                          </Tooltip>
                        </Space>
                      ),
                    },
                  ]}
                />
                <Typography.Text type="secondary">{label('trafficHint')}</Typography.Text>
              </>
            ),
          },
          {
            key: 'history',
            label: label('history') + ' (' + data.events.length + ')',
            children: (
              <Table<Attempt>
                size="small"
                dataSource={data.events}
                rowKey="at"
                pagination={{
                  defaultPageSize: 10,
                  showSizeChanger: true,
                  pageSizeOptions: [10, 25, 50, 100],
                }}
                scroll={{ x: 630 }}
                columns={[
                  {
                    title: label('attempt'),
                    render: (_, e) => (
                      <>
                        {stamp(e.at)}
                        <div>
                          {label(e.checkOnly ? 'check' : e.manual ? 'manual' : 'scheduled')}
                        </div>
                      </>
                    ),
                  },
                  {
                    title: label('result'),
                    render: (_, e) => (
                      <>
                        <Tag color={e.error ? 'error' : 'success'}>
                          {label(e.error ? 'failed' : e.checkOnly ? 'passed' : 'rotated')}
                        </Tag>
                        <div>
                          {e.checkOnly ? (
                            e.probes?.[0]?.tag
                          ) : (
                            <>
                              {e.from || '—'} → {e.to || '—'}
                            </>
                          )}
                        </div>
                        {e.error && <Typography.Text type="danger">{e.error}</Typography.Text>}
                      </>
                    ),
                  },
                  {
                    title: label('probeResult'),
                    render: (_, e) =>
                      e.probes?.length
                        ? e.probes.map((p) => (
                            <div key={p.tag}>
                              {probeTag(p)} {p.sni}
                            </div>
                          ))
                        : '—',
                  },
                ]}
              />
            ),
          },
        ]}
      />
    </Space>
  );
}
