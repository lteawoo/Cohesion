import { useRef, useState } from 'react';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import PlayerSettings from './PlayerSettings';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

function Player() {
  const player = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  return <div ref={player}>
    <button>Outside</button>
    <PlayerSettings player={player} open={open} setOpen={setOpen}>
      <select aria-label="Speed"><option>1×</option></select>
    </PlayerSettings>
  </div>;
}

it('focuses the first setting and returns focus on Escape; outside click dismisses it', async () => {
  const user = userEvent.setup();
  render(<Player />);
  const trigger = screen.getByRole('button', { name: 'filePreview.playerSettings' });
  await user.click(trigger);
  expect(document.activeElement).toBe(screen.getByRole('combobox'));
  await user.keyboard('{Escape}');
  expect(screen.queryByRole('group')).toBeNull();
  expect(document.activeElement).toBe(trigger);
  await user.click(trigger);
  await user.click(screen.getByText('Outside'));
  expect(screen.queryByRole('group')).toBeNull();
});
