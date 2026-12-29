import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { manageRequest } from './api';
import FileRequestManager from './FileRequestManager';

vi.mock('./api', () => ({ manageRequest: vi.fn() }));

it('confirms the selected nested request, cancels without ending it and sends a single DELETE', async () => {
  const user = userEvent.setup();
  const manage = vi.mocked(manageRequest);
  manage.mockResolvedValueOnce(Response.json([{ id: 13, title: 'Reports', folder: 'Team/Reports',
    token: 'test', expires: 2100000000, byteLimit: 10485760, received: 0 }])).mockResolvedValue(new Response());
  const view = render(<FileRequestManager spaceId={2} spaceName="Space" folder="" onClose={vi.fn()} />);
  const end = i18n.t('fileRequest.close');
  await vi.waitFor(() => expect(document.activeElement?.closest('[role="dialog"]')).toBeTruthy());
  await user.click(await view.findByText(end));
  expect(manage).toHaveBeenCalledTimes(1);
  expect(view.getByText(/Team\/Reports.*#13/)).toBeTruthy();
  await user.click(view.getByText(i18n.t('folderContent.cancel')));
  expect(manage).toHaveBeenCalledTimes(1);
  await user.click(view.getByText(end));
  await user.click(view.getByText(end));
  expect(manage).toHaveBeenCalledTimes(2);
  expect(manage).toHaveBeenLastCalledWith(2, '', { method: 'DELETE' }, 13);
});
