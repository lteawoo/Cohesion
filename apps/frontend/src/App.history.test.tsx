import { useState } from 'react';
import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App as AntApp, ConfigProvider } from 'antd';
import { Link, useLocation } from 'react-router';
import { expect, it, vi } from 'vitest';
import { useDiscardChanges } from '@/components/useDiscardChanges';

vi.mock('@/pages/Login', () => ({ default: () => null }));
vi.mock('@/features/auth/RequireAuth', () => ({ default: ({ children }: { children: React.ReactNode }) => children }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock('@/pages/Settings', () => ({ default: function Settings() {
  const { pathname } = useLocation();
  if (pathname === '/settings') return <Link to="/settings/general">General</Link>;
  return pathname === '/settings/general' ? <Link to="/settings/spaces">Spaces</Link> : <Editor />;
} }));

function Editor() {
  const [name, setName] = useState('');
  const [rules, setRules] = useState(false);
  useDiscardChanges(!!name);
  useDiscardChanges(rules);
  return <>
    <input value={name} onChange={event => setName(event.target.value)} />
    <button onClick={() => setRules(!rules)}>Rules</button>
  </>;
}

it('keeps drafts on cancelled history moves and resumes only the requested move on discard', async () => {
  window.history.replaceState(null, '', '/settings');
  const { default: App } = await import('./App');
  const user = userEvent.setup();
  const view = render(<ConfigProvider theme={{ token: { motion: false } }}><AntApp><App /></AntApp></ConfigProvider>);
  await user.click(await view.findByText('General'));
  await user.click(await view.findByText('Spaces'));
  await user.click(await view.findByText('Rules'));
  await user.type(view.getByRole('textbox'), 'Draft');
  window.history.back();
  await user.click(await view.findByText('drafts.continue'));
  expect(window.location.pathname).toBe('/settings/spaces');
  expect(view.getByDisplayValue('Draft')).toBeTruthy();
  await vi.waitFor(() => expect(view.queryByText('drafts.continue')).toBeNull());
  await user.clear(view.getByRole('textbox'));
  window.history.back();
  await user.click(await view.findByText('drafts.discard'));
  await view.findByText('Spaces');
  expect(window.location.pathname).toBe('/settings/general');
  window.history.forward();
  await view.findByText('Rules');
  expect(view.getByDisplayValue('')).toBeTruthy();
  await user.type(view.getByRole('textbox'), 'Another draft');
  // A queued second Back can replace the browser's pending return to the editor.
  const travel = vi.spyOn(window.history, 'go').mockImplementationOnce(() => window.history.back());
  window.history.back();
  await user.click(await view.findByText('drafts.continue'));
  travel.mockRestore();
  expect(window.location.pathname).toBe('/settings/spaces');
  expect(view.getByDisplayValue('Another draft')).toBeTruthy();
  await user.clear(view.getByRole('textbox'));
  window.history.back();
  await view.findByText('Spaces');
});
