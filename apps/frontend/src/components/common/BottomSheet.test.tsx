import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import BottomSheet from './BottomSheet';

it('names the sheet, traps focus in both directions and restores the opener on close', async () => {
  const user = userEvent.setup();
  const close = vi.fn();
  const content = (open: boolean) => <>
    <button>Opener</button>
    <BottomSheet open={open} label="Actions" onClose={close}>
      <button>First</button><button disabled>Disabled</button><button>Last</button>
    </BottomSheet>
  </>;
  const view = render(content(false));
  const trigger = view.getByText('Opener');
  trigger.focus();
  view.rerender(content(true));
  const panel = await view.findByRole('dialog', { name: 'Actions' });
  // The panel can be discoverable before its focus effect runs.
  await vi.waitFor(() => expect(document.activeElement).toBe(panel));
  await user.tab({ shift: true });
  expect(document.activeElement).toBe(view.getByText('Last'));
  await user.tab();
  expect(document.activeElement).toBe(view.getByText('First'));
  await user.keyboard('{Escape}');
  expect(close).toHaveBeenCalledTimes(1);
  view.rerender(content(false));
  expect(document.activeElement).toBe(trigger);
});
