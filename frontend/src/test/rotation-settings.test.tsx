import { expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import RotationDashboard from '@/pages/xray/balancers/RotationDashboard';
import RotationSettings from '@/pages/xray/balancers/RotationSettings';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

it('rotates a saved pool and blocks manual rotation after disabling it', async () => {
  const policy = {
    enabled: true,
    balancer: 'b1',
    minutes: 30,
    probeURL: 'https://probe.test/',
    exportInbound: 0,
    exportEmail: '',
  };
  const endpoint = '/panel/api/xray/rotation';
  vi.mocked(HttpUtil.get).mockResolvedValue(new Msg(true, '', policy));
  vi.mocked(HttpUtil.post).mockResolvedValue(new Msg(true, '', null));
  const refresh = vi.fn().mockResolvedValue(undefined);
  const { container } = renderWithProviders(<RotationSettings tags={['b1']} refresh={refresh} />);
  fireEvent.click(container.querySelector('button')!);
  const toggle = await screen.findByRole('switch');
  expect(HttpUtil.get).toHaveBeenCalledWith(endpoint);
  const rotate = document.querySelector<HTMLButtonElement>('.ant-card-body button.ant-btn')!;
  fireEvent.click(rotate);
  await waitFor(() => expect(refresh).toHaveBeenCalledTimes(1));
  expect(HttpUtil.post).toHaveBeenCalledWith(
    endpoint + '/now',
    { balancer: 'b1' },
    expect.anything(),
  );
  fireEvent.click(toggle);
  expect(rotate.disabled).toBe(true);
  fireEvent.click(document.querySelector('.ant-modal-footer .ant-btn-primary')!);
  await waitFor(() => expect(HttpUtil.post).toHaveBeenCalledTimes(2));
  const [url, data] = vi.mocked(HttpUtil.post).mock.calls[1];
  expect(url).toBe(endpoint);
  expect(JSON.parse((data as { settings: string }).settings)).toEqual({
    ...policy,
    exportAllSNI: false,
    additionalExports: [],
    additional: [],
    enabled: false,
  });
  expect(rotate.disabled).toBe(true);
});

it('targets just the second pool and removes it explicitly', async () => {
  vi.clearAllMocks();
  const p = { enabled: true, balancer: 'b1', minutes: 30, probeURL: 'https://probe.test/' };
  const second = { ...p, balancer: 'b2', minutes: 5 };
  vi.mocked(HttpUtil.get).mockResolvedValue(
    new Msg(true, '', { ...p, exportInbound: 0, exportEmail: '', additional: [second] }),
  );
  vi.mocked(HttpUtil.post).mockResolvedValue(new Msg(true, '', null));
  const refresh = vi.fn().mockResolvedValue(undefined);
  const { container } = renderWithProviders(
    <RotationSettings tags={['b1', 'b2']} refresh={refresh} />,
  );
  fireEvent.click(container.querySelector('button')!);
  await waitFor(() => expect(screen.getAllByRole('switch')).toHaveLength(2));
  const cards = document.querySelectorAll('.ant-modal .ant-card');
  fireEvent.click(cards[1].querySelector('.ant-card-body button.ant-btn')!);
  await waitFor(() => expect(refresh).toHaveBeenCalledTimes(1));
  expect(HttpUtil.post).toHaveBeenCalledWith(
    '/panel/api/xray/rotation/now',
    { balancer: 'b2' },
    expect.anything(),
  );
  fireEvent.click(cards[1].querySelector('.ant-card-extra button')!);
  await waitFor(() => expect(screen.getAllByRole('switch')).toHaveLength(1));
  fireEvent.click(document.querySelector('.ant-modal-footer .ant-btn-primary')!);
  await waitFor(() => expect(HttpUtil.post).toHaveBeenCalledTimes(2));
  expect(
    JSON.parse((vi.mocked(HttpUtil.post).mock.calls[1][1] as { settings: string }).settings),
  ).toEqual({
    ...p,
    exportInbound: 0,
    exportEmail: '',
    exportAllSNI: false,
    additionalExports: [],
    additional: [],
  });
});

it('loads a legacy export and keeps the second rule active when disabling the first', async () => {
  vi.clearAllMocks();
  const p = { enabled: false, balancer: '', minutes: 30, probeURL: '' };
  const extra = { enabled: true, inbound: 8, email: 'second' };
  vi.mocked(HttpUtil.get)
    .mockResolvedValueOnce(
      new Msg(true, '', {
        ...p,
        exportInbound: 6,
        exportEmail: 'first',
        additionalExports: [extra],
      }),
    )
    .mockResolvedValueOnce(
      new Msg(true, '', [
        { id: 6, remark: 'west', count: 3, clients: ['first'] },
        { id: 8, remark: 'east', count: 2, clients: ['second'] },
      ]),
    );
  vi.mocked(HttpUtil.post).mockResolvedValue(new Msg(true, '', null));
  const { container } = renderWithProviders(<RotationSettings tags={[]} refresh={vi.fn()} />);
  fireEvent.click(container.querySelector('button')!);
  await waitFor(() => expect(screen.getAllByRole('switch')).toHaveLength(5));
  expect(screen.getByText('first')).toBeTruthy();
  expect(screen.getByText('second')).toBeTruthy();
  fireEvent.click(screen.getAllByRole('switch')[0]);
  fireEvent.click(document.querySelector('.ant-modal-footer .ant-btn-primary')!);
  await waitFor(() => expect(HttpUtil.post).toHaveBeenCalledTimes(1));
  const [, data] = vi.mocked(HttpUtil.post).mock.calls[0];
  expect(JSON.parse((data as { settings: string }).settings)).toEqual({
    ...p,
    additional: [],
    exportInbound: 0,
    exportEmail: '',
    exportAllSNI: false,
    additionalExports: [{ inbound: 6, email: 'first', enabled: false }, extra],
  });
});
it('opts just the selected export into all 50 names', async () => {
  vi.clearAllMocks();
  const p = {
    enabled: false,
    balancer: '',
    minutes: 30,
    probeURL: '',
    exportInbound: 6,
    exportEmail: 'west',
  };
  vi.mocked(HttpUtil.get)
    .mockResolvedValueOnce(new Msg(true, '', p))
    .mockResolvedValueOnce(
      new Msg(true, '', [{ id: 6, remark: 'west', count: 50, clients: ['west'] }]),
    );
  vi.mocked(HttpUtil.post).mockResolvedValue(new Msg(true, '', null));
  const { container } = renderWithProviders(<RotationSettings tags={[]} refresh={vi.fn()} />);
  fireEvent.click(container.querySelector('button')!);
  await screen.findByText(/3 \/ 50/);
  fireEvent.click(screen.getAllByRole('switch')[1]);
  await screen.findByText(/50 \/ 50/);
  fireEvent.click(document.querySelector('.ant-modal-footer .ant-btn-primary')!);
  await waitFor(() => expect(HttpUtil.post).toHaveBeenCalledTimes(1));
  const [, data] = vi.mocked(HttpUtil.post).mock.calls[0];
  expect(JSON.parse((data as { settings: string }).settings)).toEqual({
    ...p,
    additional: [],
    exportAllSNI: true,
    additionalExports: [],
  });
});

it('reads the live route only in monitoring and leaves unsaved edits alone', async () => {
  vi.clearAllMocks();
  const p = {
    enabled: true,
    balancer: 'b1',
    minutes: 30,
    probeURL: 'https://probe.test/',
    exportInbound: 0,
    exportEmail: '',
  };
  const now = Date.now();
  const probe = { tag: 'west-1', sni: 'a.test', ok: true, duration: 42, at: now };
  const data = {
    enabled: true,
    running: false,
    live: true,
    current: 'west-1',
    updated: now,
    last: now,
    next: now + 60000,
    successes: 1,
    failures: 0,
    routes: [
      { tag: 'west-1', sni: 'a.test', shortId: 'abcd', up: 1024, down: 2048, probe },
      { tag: 'west-2', sni: 'b.test', shortId: 'ef', up: null, down: null },
    ],
    events: [{ at: now, from: 'west-2', to: 'west-1', manual: false, probes: [probe] }],
  };
  vi.mocked(HttpUtil.get)
    .mockResolvedValueOnce(new Msg(true, '', p))
    .mockResolvedValueOnce(new Msg(true, '', []))
    .mockResolvedValue(new Msg(true, '', data));
  const { container } = renderWithProviders(<RotationSettings tags={['b1']} refresh={vi.fn()} />);
  fireEvent.click(container.querySelector('button')!);
  fireEvent.click(await screen.findByRole('switch'));
  expect(HttpUtil.get).toHaveBeenCalledTimes(2);
  const nav = document.querySelectorAll('.ant-segmented-item');
  fireEvent.click(nav[1]);
  await waitFor(() => expect(screen.getAllByText('a.test').length).toBeGreaterThan(0));
  expect(HttpUtil.get).toHaveBeenLastCalledWith(
    '/panel/api/xray/rotation/status',
    { balancer: 'b1' },
    expect.anything(),
  );
  expect(screen.getByText('2.00 KB')).toBeTruthy();
  expect(screen.getByText('b.test')).toBeTruthy();
  fireEvent.click(screen.getAllByRole('tab')[1]);
  expect(await screen.findByText('west-2 → west-1')).toBeTruthy();
  fireEvent.click(nav[0]);
  expect((await screen.findByRole('switch')).getAttribute('aria-checked')).toBe('false');
  expect(HttpUtil.post).not.toHaveBeenCalled();
});

it('checks one route without switching and displays daily deltas and exclusions', async () => {
  vi.clearAllMocks();
  const routes = ['a', 'b', 'c'].map((tag) => ({
    tag,
    sni: tag + '.test',
    shortId: '00',
    up: 2048,
    down: 0,
    dayUp: 1024,
    dayDown: 0,
    excluded: false,
  }));
  const snapshot = {
    enabled: true,
    live: true,
    current: 'a',
    routes,
    events: [],
    successes: 0,
    failures: 0,
  };
  vi.mocked(HttpUtil.get).mockResolvedValue(new Msg(true, '', snapshot));
  vi.mocked(HttpUtil.post).mockResolvedValue(new Msg(true, '', null));
  const { container } = renderWithProviders(<RotationDashboard tags={['b1']} />);
  await screen.findByText('b.test');
  fireEvent.click(container.querySelectorAll('.ant-segmented-item')[1]);
  expect(screen.getAllByText('1.00 KB')).toHaveLength(3);
  const buttons = () => container.querySelectorAll('tbody tr[data-row-key="b"] button');
  fireEvent.click(buttons()[0]);
  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/xray/rotation/route',
      { balancer: 'b1', tag: 'b', sni: 'b.test', action: 'check' },
      expect.anything(),
    ),
  );
  await waitFor(() => expect(HttpUtil.get).toHaveBeenCalledTimes(2));
  vi.mocked(HttpUtil.get).mockResolvedValue(
    new Msg(true, '', {
      ...snapshot,
      routes: routes.map((r) => ({ ...r, excluded: r.tag === 'b' })),
    }),
  );
  await waitFor(() => expect(buttons()[1].hasAttribute('disabled')).toBe(false));
  fireEvent.click(buttons()[1]);
  await waitFor(() =>
    expect(
      container.querySelector('tr[data-row-key="a"] .ant-btn-link')?.hasAttribute('disabled'),
    ).toBe(true),
  );
  expect(vi.mocked(HttpUtil.post).mock.calls[1][1]).toMatchObject({ action: 'exclude', tag: 'b' });
  await waitFor(() => expect(buttons()[1].hasAttribute('disabled')).toBe(false));
  fireEvent.click(buttons()[1]);
  await waitFor(() =>
    expect(vi.mocked(HttpUtil.post).mock.calls[2][1]).toMatchObject({
      action: 'include',
      tag: 'b',
    }),
  );
});
