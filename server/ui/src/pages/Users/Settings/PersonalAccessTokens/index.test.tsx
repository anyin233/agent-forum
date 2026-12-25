/*
 * Licensed to the Apache Software Foundation (ASF) under one
 * or more contributor license agreements.  See the NOTICE file
 * distributed with this work for additional information
 * regarding copyright ownership.  The ASF licenses this file
 * to you under the Apache License, Version 2.0 (the
 * "License"); you may not use this file except in compliance
 * with the License.  You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

// @vitest-environment jsdom

import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

import PersonalAccessTokens from './index';

const { list, createToken, reauthenticate, revokeToken, captchaHook } =
  vi.hoisted(() => ({
    list: {
      data: [] as any[] | undefined,
      error: undefined as any,
      isLoading: false,
      mutate: vi.fn(),
    },
    createToken: vi.fn(),
    reauthenticate: vi.fn(),
    revokeToken: vi.fn(),
    captchaHook: vi.fn(),
  }));

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock('@/services', () => ({
  usePersonalAccessTokens: () => list,
  createPersonalAccessToken: createToken,
  revokePersonalAccessToken: revokeToken,
  reauthenticate,
}));

vi.mock('@/stores', () => ({
  loggedUserInfoStore: (selector) =>
    selector({ user: { have_password: true } }),
}));

vi.mock('@/hooks', () => ({
  useToast: () => ({ onShow: vi.fn() }),
}));

vi.mock('@/utils/pluginKit', () => ({
  useCaptchaPlugin: captchaHook,
}));

beforeEach(() => {
  vi.resetAllMocks();
  list.data = [];
  list.error = undefined;
  list.isLoading = false;
  revokeToken.mockResolvedValue(undefined);
  reauthenticate.mockResolvedValue(undefined);
  list.mutate.mockResolvedValue(undefined);
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function createButton() {
  const buttons = screen.getAllByRole('button', { name: 'create' });
  return buttons[buttons.length - 1] as HTMLButtonElement;
}
function fillCreate(name = 'test-token') {
  fireEvent.click(screen.getByRole('button', { name: 'create' }));
  fireEvent.change(screen.getByRole('textbox'), { target: { value: name } });
}
function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

test('acting on behalf of the user is an explicit choice that implies writing', async () => {
  createToken.mockResolvedValue({ token: 'delegate-secret' });
  render(<PersonalAccessTokens />);

  fireEvent.click(screen.getByRole('button', { name: 'create' }));
  const box = (scope: string) =>
    screen.getByLabelText(new RegExp(`scope\\.${scope}`)) as HTMLInputElement;
  expect(box('read')).toMatchObject({ checked: true, disabled: true });
  expect(box('write').checked).toBe(true);
  expect(box('on_behalf_of').checked).toBe(false);
  expect(box('import').checked).toBe(false);
  expect(createButton().disabled).toBe(true);

  fireEvent.change(screen.getByRole('textbox'), {
    target: { value: 'delegate' },
  });
  fireEvent.click(box('write'));
  fireEvent.click(box('on_behalf_of'));
  expect(box('write')).toMatchObject({ checked: true, disabled: true });
  fireEvent.click(createButton());
  await waitFor(() =>
    expect(createToken).toHaveBeenCalledWith(
      expect.objectContaining({ name: 'delegate', scopes: ['on_behalf_of'] }),
    ),
  );
  expect(await screen.findByText(/claude mcp add/)).not.toBeNull();
});

test('guards token creation until the one-time secret is available', async () => {
  const request = deferred<{ token: string }>();
  createToken.mockReturnValue(request.promise);
  render(<PersonalAccessTokens />);
  fillCreate();
  const submit = createButton();
  act(() => {
    fireEvent.click(submit);
    fireEvent.click(submit);
  });
  expect(createToken).toHaveBeenCalledTimes(1);
  expect(submit.disabled).toBe(true);
  await act(async () => {
    request.resolve({ token: 'one-time-secret' });
  });
  expect(screen.getByDisplayValue('one-time-secret')).not.toBeNull();
});

test('guards reauthentication through the subsequent token creation', async () => {
  const auth = deferred<void>();
  const creation = deferred<{ token: string }>();
  createToken
    .mockRejectedValueOnce({
      reason: 'error.personal_access_token.reauthentication_required',
    })
    .mockReturnValueOnce(creation.promise);
  reauthenticate.mockReturnValue(auth.promise);
  render(<PersonalAccessTokens />);
  fillCreate();
  fireEvent.click(createButton());
  const password = await screen.findByPlaceholderText('password');
  fireEvent.change(password, { target: { value: 'test-password' } });
  const submit = screen.getByRole('button', {
    name: 'continue',
  }) as HTMLButtonElement;
  act(() => {
    fireEvent.click(submit);
    fireEvent.click(submit);
  });
  expect(reauthenticate).toHaveBeenCalledTimes(1);
  expect(submit.disabled).toBe(true);
  await act(async () => {
    auth.resolve();
  });
  await waitFor(() => expect(createToken).toHaveBeenCalledTimes(2));
  const create = createButton();
  expect(create.disabled).toBe(true);
  fireEvent.click(create);
  expect(createToken).toHaveBeenCalledTimes(2);
  await act(async () => {
    creation.resolve({ token: 'reauthenticated-secret' });
  });
  expect(screen.getByDisplayValue('reauthenticated-secret')).not.toBeNull();
});

test('dismissal clears the password and cancels pending reauthentication data', async () => {
  let callback: (() => void) | undefined;
  captchaHook.mockReturnValue({
    check: vi.fn((next) => {
      callback = next;
    }),
    resolveCaptchaReq: vi.fn(),
    close: vi.fn().mockResolvedValue(undefined),
  });
  createToken.mockRejectedValue({
    reason: 'error.personal_access_token.reauthentication_required',
  });
  render(<PersonalAccessTokens />);
  fillCreate();
  fireEvent.click(createButton());
  fireEvent.change(await screen.findByPlaceholderText('password'), {
    target: { value: 'discard-this-password' },
  });
  fireEvent.click(screen.getByRole('button', { name: 'continue' }));
  const closes = screen.getAllByRole('button', { name: 'Close' });
  fireEvent.click(closes[closes.length - 1]);
  await act(async () => {
    callback?.();
  });
  expect(reauthenticate).not.toHaveBeenCalled();
  fireEvent.click(createButton());
  expect(
    ((await screen.findByPlaceholderText('password')) as HTMLInputElement)
      .value,
  ).toBe('');
});

test('temporarily unavailable tokens stay visible and revocable by default', async () => {
  list.data = [
    {
      id: 11,
      name: 'disabled-token',
      status: 'temporarily_unavailable',
      scopes: ['read'],
      expires_at: 2000000000,
    },
    {
      id: 12,
      name: 'expired-token',
      status: 'expired',
      scopes: [],
      expires_at: 1,
    },
    {
      id: 13,
      name: 'revoked-token',
      status: 'revoked',
      scopes: [],
      expires_at: 2000000000,
    },
  ];
  vi.spyOn(window, 'confirm').mockReturnValue(true);
  render(<PersonalAccessTokens />);
  expect(screen.getByText('disabled-token')).not.toBeNull();
  expect(screen.queryByText('expired-token')).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'revoke' }));
  await waitFor(() => expect(revokeToken).toHaveBeenCalledWith(11));
  fireEvent.click(screen.getByLabelText('show_inactive'));
  expect(screen.getByText('expired-token')).not.toBeNull();
  expect(screen.getByText('revoked-token')).not.toBeNull();
  expect(screen.getAllByRole('button', { name: 'revoke' })).toHaveLength(1);
});

test('distinguishes loading and retryable fetch failure from a successful empty list', () => {
  list.data = undefined;
  list.isLoading = true;
  const { rerender } = render(<PersonalAccessTokens />);
  expect(screen.getByRole('status').textContent).toContain('loading');
  expect(screen.queryByText('empty')).toBeNull();
  list.isLoading = false;
  list.error = new Error('timeout');
  rerender(<PersonalAccessTokens />);
  expect(screen.getByRole('alert').textContent).toContain('load_failed');
  expect(screen.queryByText('empty')).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'retry' }));
  expect(list.mutate).toHaveBeenCalledTimes(1);
  list.data = [];
  list.error = undefined;
  rerender(<PersonalAccessTokens />);
  expect(screen.getByText('empty')).not.toBeNull();
  expect(screen.queryByRole('alert')).toBeNull();
});
