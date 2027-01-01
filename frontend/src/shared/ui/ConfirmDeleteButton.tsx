import React, { useEffect, useRef, useState } from 'react';
import { Trash2 } from 'lucide-react';
import './ConfirmDeleteButton.css';

export interface ConfirmDeleteButtonProps {
  onConfirm: () => void | Promise<void>;
  label?: string;
  confirmLabel?: string;
  title?: string;
  ariaLabel?: string;
  disabled?: boolean;
  size?: 'sm' | 'xs';
  variant?: 'icon' | 'button';
  className?: string;
}

/**
 * Lightweight inline two-step destructive confirmation button.
 * 1st click arms a crisp danger pill (auto-cancels on Esc, outside click, or after 3.5s);
 * 2nd click executes `onConfirm` cleanly without native window.confirm popups.
 */
export function ConfirmDeleteButton({
  onConfirm,
  label,
  confirmLabel = '确认删?',
  title = '删除',
  ariaLabel,
  disabled = false,
  size = 'sm',
  variant = label ? 'button' : 'icon',
  className = '',
}: ConfirmDeleteButtonProps) {
  const [armed, setArmed] = useState(false);
  const btnRef = useRef<HTMLButtonElement | null>(null);
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    if (!armed) return;
    timerRef.current = window.setTimeout(() => setArmed(false), 3500);
    const onPointerDown = (e: MouseEvent) => {
      if (btnRef.current && !btnRef.current.contains(e.target as Node)) {
        setArmed(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setArmed(false);
      }
    };
    document.addEventListener('mousedown', onPointerDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current);
        timerRef.current = null;
      }
      document.removeEventListener('mousedown', onPointerDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [armed]);

  const handleClick = (e: React.MouseEvent<HTMLButtonElement>) => {
    e.stopPropagation();
    if (disabled) return;
    if (!armed) {
      setArmed(true);
      return;
    }
    setArmed(false);
    void onConfirm();
  };

  return (
    <button
      ref={btnRef}
      type="button"
      disabled={disabled}
      className={`cdb-btn is-${variant} is-${size}${armed ? ' is-armed' : ''}${className ? ` ${className}` : ''}`}
      title={armed ? '再次点击确认执行，Esc 或 3.5 秒后取消' : title}
      aria-label={armed ? confirmLabel : ariaLabel || title}
      aria-live="polite"
      onClick={handleClick}
    >
      <Trash2 size={size === 'xs' ? 12 : 13} strokeWidth={1.85} />
      {armed ? <span className="cdb-label">{confirmLabel}</span> : label ? <span className="cdb-label">{label}</span> : null}
    </button>
  );
}
