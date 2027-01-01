import React from 'react';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ConfirmDeleteButton } from '../ConfirmDeleteButton';

describe('ConfirmDeleteButton', () => {
  it('requires two clicks before invoking onConfirm and disarms afterwards', () => {
    const onConfirm = vi.fn();
    render(<ConfirmDeleteButton onConfirm={onConfirm} title="删除条目" confirmLabel="确认删?" />);

    const btn = screen.getByRole('button', { name: '删除条目' });
    fireEvent.click(btn);
    expect(onConfirm).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: '确认删?' })).toHaveTextContent('确认删?');

    fireEvent.click(screen.getByRole('button', { name: '确认删?' }));
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('button', { name: '删除条目' })).toBeInTheDocument();
  });

  it('auto-cancels armed state on Escape, outside click, and after 3.5s timeout', () => {
    vi.useFakeTimers();
    const onConfirm = vi.fn();
    render(
      <div>
        <ConfirmDeleteButton onConfirm={onConfirm} title="移出账号" confirmLabel="确认移出?" />
        <button type="button">外部区域</button>
      </div>,
    );

    // 1. Cancel via Escape
    fireEvent.click(screen.getByRole('button', { name: '移出账号' }));
    expect(screen.getByRole('button', { name: '确认移出?' })).toBeInTheDocument();
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(screen.getByRole('button', { name: '移出账号' })).toBeInTheDocument();

    // 2. Cancel via outside click
    fireEvent.click(screen.getByRole('button', { name: '移出账号' }));
    fireEvent.mouseDown(screen.getByRole('button', { name: '外部区域' }));
    expect(screen.getByRole('button', { name: '移出账号' })).toBeInTheDocument();

    // 3. Cancel via 3.5s auto timeout
    fireEvent.click(screen.getByRole('button', { name: '移出账号' }));
    act(() => {
      vi.advanceTimersByTime(3600);
    });
    expect(screen.getByRole('button', { name: '移出账号' })).toBeInTheDocument();
    expect(onConfirm).not.toHaveBeenCalled();
    vi.useRealTimers();
  });
});
