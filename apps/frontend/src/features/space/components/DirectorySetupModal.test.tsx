import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ChangeEvent, ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import DirectorySetupModal from './DirectorySetupModal';
import { ApiError } from '@/api/error';
import type { SpaceRootValidationResult } from '../types';

const h = vi.hoisted(() => {
  const messageApi = {
    success: vi.fn(),
    error: vi.fn(),
  };
  const storeState = {
    createSpace: vi.fn<(name: string, path: string) => Promise<void>>(),
    validateSpaceRoot: vi.fn<(path: string) => Promise<SpaceRootValidationResult>>(),
  };

  return {
    messageApi,
    storeState,
    t: (key: string) => key,
  };
});

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: h.t,
  }),
}));

vi.mock('antd', () => {
  const App = Object.assign(
    ({ children }: { children: ReactNode }) => <div>{children}</div>,
    {
      useApp: () => ({
        message: h.messageApi,
      }),
    }
  );

  return {
    Alert: ({
      message,
      description,
    }: {
      message?: ReactNode;
      description?: ReactNode;
    }) => (
      <div>
        {message ? <div>{message}</div> : null}
        {description ? <div>{description}</div> : null}
      </div>
    ),
    App,
    Input: ({
      value,
      onChange,
      placeholder,
      disabled,
    }: {
      value?: string;
      onChange?: (event: ChangeEvent<HTMLInputElement>) => void;
      placeholder?: string;
      disabled?: boolean;
    }) => (
      <input
        value={value}
        onChange={onChange}
        placeholder={placeholder}
        disabled={disabled}
      />
    ),
    Modal: ({
      open,
      title,
      children,
      onOk,
      onCancel,
      okButtonProps,
      cancelButtonProps,
    }: {
      open: boolean;
      title?: ReactNode;
      children: ReactNode;
      onOk?: () => void;
      onCancel?: () => void;
      okButtonProps?: { disabled?: boolean; loading?: boolean };
      cancelButtonProps?: { disabled?: boolean };
    }) => open ? (
      <div>
        {title ? <h2>{title}</h2> : null}
        {children}
        <button type="button" onClick={onOk} disabled={okButtonProps?.disabled}>
          {okButtonProps?.loading ? 'loading' : 'ok'}
        </button>
        <button type="button" onClick={onCancel} disabled={cancelButtonProps?.disabled}>
          cancel
        </button>
      </div>
    ) : null,
    theme: {
      useToken: () => ({
        token: {
          colorError: '#ff4d4f',
          colorBorder: '#d9d9d9',
        },
      }),
    },
  };
});

vi.mock('../../browse/components/FolderTree', () => ({
  default: ({ onSelect }: { onSelect: (path: string) => void }) => (
    <div>
      <button type="button" onClick={() => onSelect('/valid')}>
        select-valid
      </button>
      <button type="button" onClick={() => onSelect('/denied')}>
        select-denied
      </button>
      <button type="button" onClick={() => onSelect('/home')}>
        select-home
      </button>
    </div>
  ),
}));

vi.mock('@/stores/spaceStore', () => ({
  useSpaceStore: (selector: (state: typeof h.storeState) => unknown) => selector(h.storeState),
}));

describe('DirectorySetupModal', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    h.storeState.createSpace.mockResolvedValue();
    h.storeState.validateSpaceRoot.mockImplementation(async (path: string) => {
      if (path === '/valid') return { valid: true, code: 'valid' };
      return { valid: false, code: path === '/home' ? 'reserved_storage_overlap' : 'permission_denied' };
    });
  });

  it('enables creation after a selected root validates successfully', async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();
    const view = render(<DirectorySetupModal isOpen={true} onClose={onClose} />);

    await user.click(view.getByRole('button', { name: 'select-valid' }));

    await view.findByText('directorySetup.validation.valid');
    expect(h.storeState.validateSpaceRoot).toHaveBeenCalledWith('/valid');
    expect(view.getByDisplayValue('valid')).not.toBeNull();
    expect(view.getByText('directorySetup.validation.valid')).not.toBeNull();

    const okButton = view.getByRole('button', { name: 'ok' });
    expect(okButton).toHaveProperty('disabled', false);

    await user.click(okButton);

    await vi.waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(h.storeState.createSpace).toHaveBeenCalledWith('valid', '/valid');
    expect(h.messageApi.success).toHaveBeenCalledWith('directorySetup.createSuccess');
  });

  it('blocks submit and shows permission guidance when the selected root is unreadable', async () => {
    const user = userEvent.setup();
    const view = render(<DirectorySetupModal isOpen={true} onClose={vi.fn()} />);

    await user.click(view.getByRole('button', { name: 'select-denied' }));

    await view.findByText('directorySetup.validation.permissionDenied');
    expect(h.storeState.validateSpaceRoot).toHaveBeenCalledWith('/denied');
    expect(view.getByText('directorySetup.validation.permissionDenied')).not.toBeNull();
    expect(view.getByText('directorySetup.validation.permissionDeniedHint')).not.toBeNull();
    expect(view.getByRole('button', { name: 'ok' })).toHaveProperty('disabled', true);
    expect(h.storeState.createSpace).not.toHaveBeenCalled();
  });

  it('clears the overlap warning when a valid folder is selected', async () => {
    const user = userEvent.setup();
    const view = render(<DirectorySetupModal isOpen={true} onClose={vi.fn()} />);
    const okButton = view.getByRole('button', { name: 'ok' });

    await user.click(view.getByRole('button', { name: 'select-home' }));
    await view.findByText('directorySetup.validation.reservedStorageOverlap');
    expect(view.getByText('directorySetup.validation.reservedStorageOverlapHint')).not.toBeNull();
    expect(view.queryByText('directorySetup.validation.permissionDeniedHint')).toBeNull();
    expect(okButton).toHaveProperty('disabled', true);

    await user.click(view.getByRole('button', { name: 'select-valid' }));
    await view.findByText('directorySetup.validation.valid');
    expect(view.queryByText('directorySetup.validation.reservedStorageOverlap')).toBeNull();
    expect(okButton).toHaveProperty('disabled', false);
    await user.click(okButton);
    expect(h.storeState.createSpace).toHaveBeenCalledWith('home', '/valid');
  });

  it.each([
    ['permission_denied', 'permissionDenied'],
    ['reserved_storage_overlap', 'reservedStorageOverlap'],
  ])('keeps the modal open and shows %s after create-time revalidation', async (code: string, translation: string) => {
    const user = userEvent.setup();
    const onClose = vi.fn();
    h.storeState.createSpace.mockRejectedValue(
      new ApiError('Root validation failed', {
        status: 403,
        code,
      })
    );

    const view = render(<DirectorySetupModal isOpen={true} onClose={onClose} />);

    await user.click(view.getByRole('button', { name: 'select-valid' }));

    await view.findByText('directorySetup.validation.valid');
    const okButton = view.getByRole('button', { name: 'ok' });
    expect(okButton).toHaveProperty('disabled', false);

    await user.click(okButton);

    await view.findByText(`directorySetup.validation.${translation}Hint`);
    expect(h.storeState.createSpace).toHaveBeenCalledWith('valid', '/valid');
    expect(h.messageApi.error).toHaveBeenCalledWith(`directorySetup.validation.${translation}`);
    expect(onClose).not.toHaveBeenCalled();
    expect(view.getByText('directorySetup.title')).not.toBeNull();
  });
});
