import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { afterEach, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import FileDrop from './FileDrop';
import { readSubmission } from './pendingSubmission';

afterEach(() => {
  vi.unstubAllGlobals();
  sessionStorage.clear();
});

it('lets a guest pick another file after the initial submission is rejected and resumes accepted submissions', async () => {
  const fetch = vi.fn()
    .mockResolvedValueOnce(Response.json({ title: 'Guest upload' }))
    .mockResolvedValueOnce(Response.json({ error: 'Request capacity unavailable' }, { status: 409 }))
    .mockResolvedValueOnce(Response.json({ status: 'active', offset: 0 }))
    .mockRejectedValueOnce(new Error('Connection lost'));
  vi.stubGlobal('fetch', fetch);
  const user = userEvent.setup();
  const view = render(<MemoryRouter initialEntries={['/request#test-link']}><FileDrop /></MemoryRouter>);
  await view.findByRole('heading', { name: 'Guest upload' });
  const input = view.container.querySelector('input[type=file]') as HTMLInputElement;

  await user.upload(input, new File(['too large'], 'first.txt'));
  expect(await view.findByText(i18n.t('fileRequest.capacity'))).toBeTruthy();
  expect(readSubmission('test-link')).toBeNull();
  expect(view.getByText(i18n.t('fileRequest.select')).closest('button')?.disabled).toBe(false);

  await user.upload(input, new File(['ok'], 'second.txt'));
  expect(await view.findByText(i18n.t('fileRequest.submitError'))).toBeTruthy();
  expect(readSubmission('test-link')).toMatchObject({ name: 'second.txt' });
  expect(view.getByText(i18n.t('fileRequest.resume')).closest('button')?.disabled).toBe(false);
});
