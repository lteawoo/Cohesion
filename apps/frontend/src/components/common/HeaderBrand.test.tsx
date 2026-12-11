import { cleanup, render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import HeaderBrand from './HeaderBrand';

afterEach(cleanup);

describe('HeaderBrand', () => {
  it('renders decorative brand icon alongside text without changing button accessibility', async () => {
    const onClick = vi.fn();
    const user = userEvent.setup();

    const view = render(<HeaderBrand text="Cohesion" onClick={onClick} ariaLabel="홈으로 이동" />);

    const button = view.getByRole('button', { name: '홈으로 이동' });
    const icon = button.querySelector('svg');
    expect(icon).not.toBeNull();
    expect(icon?.getAttribute('aria-hidden')).toBe('true');
    expect(button.textContent).toBe('Cohesion');

    await user.click(button);
    button.focus();
    await user.keyboard('{Enter}');
    await user.keyboard(' ');

    expect(onClick).toHaveBeenCalledTimes(3);
  });

  it('uses text as accessible name when ariaLabel is omitted', () => {
    const view = render(<HeaderBrand text="Cohesion" onClick={vi.fn()} />);

    expect(view.getByRole('button', { name: 'Cohesion' })).toBeTruthy();
  });
});
