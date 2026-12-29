import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, useLocation, useNavigate } from 'react-router';
import { afterEach, expect, it, vi } from 'vitest';
import { useSpaceStore } from '@/stores/spaceStore';
import { AppliedSearchFilters } from './SearchControls';

vi.mock('react-i18next', async (importOriginal) => ({
  ...await importOriginal<typeof import('react-i18next')>(),
  useTranslation: () => ({
    t: (key: string, options?: { condition?: string }) => options?.condition ?? key,
  }),
}));

afterEach(() => useSpaceStore.getState().clearSpaces());

function Result() {
  const { search } = useLocation();
  const navigate = useNavigate();
  return <>
    <button id="open-search-filters">Filters</button>
    <AppliedSearchFilters />
    <output>{search}</output>
    <button onClick={() => navigate(-1)}>Back</button>
  </>;
}

it('clears a scope with its folder, restores it from history and preserves query and order', async () => {
  useSpaceStore.setState({ spaces: [{ id: 7, space_name: 'Team' }] });
  const user = userEvent.setup();
  const query = '?q=hello&sort=-name&spaceId=7&folder=work&kind=file&ext=txt&minSize=0';
  const view = render(<MemoryRouter initialEntries={['/search' + query]}><Result /></MemoryRouter>);
  const scope = view.getByRole('button', { name: 'searchFilters.scope Team' });
  expect(view.getByText('searchFilters.folderPath /work')).toBeTruthy();
  expect(view.getByText('searchFilters.minSize 0')).toBeTruthy();
  scope.focus();
  const folder = view.getByRole('button', { name: /folderPath/ });
  // jsdom does not infer :focus-visible from Tab.
  const matches = folder.matches.bind(folder);
  vi.spyOn(folder, 'matches').mockImplementation((selector: string) =>
    selector === ':focus-visible' || matches(selector));
  folder.scrollIntoView = vi.fn();
  await user.tab();
  expect(document.activeElement).toBe(folder);
  expect(folder.scrollIntoView).toHaveBeenCalledWith({ block: 'nearest', inline: 'nearest' });
  await user.tab({ shift: true });
  await user.keyboard('{Enter}');
  expect(view.getByText('?q=hello&sort=-name&kind=file&ext=txt&minSize=0')).toBeTruthy();
  expect(document.activeElement).toBe(view.getByRole('button', { name: /searchFilters.kind/ }));
  await user.click(view.getByText('Back'));
  expect(await view.findByText(query)).toBeTruthy();
  await user.click(view.getByText('searchFilters.ext txt'));
  expect(view.getByText(query.replace('&ext=txt', ''))).toBeTruthy();
  await user.click(view.getByText('searchFilters.clearAll (4)'));
  expect(view.getByText('?q=hello&sort=-name')).toBeTruthy();
  expect(view.queryByRole('group')).toBeNull();
  expect(document.activeElement).toBe(view.getByText('Filters'));
});
