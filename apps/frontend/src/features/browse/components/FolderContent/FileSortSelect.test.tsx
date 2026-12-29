import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { act } from 'react';
import { expect, it, vi } from 'vitest';
import FileSortSelect from './FileSortSelect';

vi.mock('react-i18next', async (importOriginal) => ({
  ...await importOriginal<typeof import('react-i18next')>(),
  useTranslation: () => ({ t: (key: string) => key }),
}));

it('closes the sort list after a quick click on an option', async () => {
  const user = userEvent.setup();
  const onChange = vi.fn();
  const view = render(
    <FileSortSelect value={{ sortBy: 'name', sortOrder: 'ascend' }} onChange={onChange} />,
  );
  const picker = view.getByRole('combobox', { name: 'browseMenu.sortLabel' });
  await user.click(picker);
  expect(picker.getAttribute('aria-expanded')).toBe('true');

  const option = view.getByText('browseMenu.sortNameDesc');
  // Keep the press and click in one task to exercise fast mouse and touch input.
  act(() => {
    option.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }));
    option.dispatchEvent(new MouseEvent('mouseup', { bubbles: true }));
    option.click();
  });

  expect(onChange).toHaveBeenCalledOnce();
  expect(onChange).toHaveBeenCalledWith({ sortBy: 'name', sortOrder: 'descend' });
  await vi.waitFor(() => expect(picker.getAttribute('aria-expanded')).toBe('false'));
});
