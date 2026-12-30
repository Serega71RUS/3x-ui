import { expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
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
  ).toEqual({ ...p, exportInbound: 0, exportEmail: '', additional: [] });
});
