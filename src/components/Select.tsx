import React, { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Check, ChevronDown } from "lucide-react";

export interface SelectOption {
  value: string;
  label: string;
}

interface SelectProps {
  value: string;
  options: SelectOption[];
  onChange: (value: string) => void;
  size?: "sm" | "md" | "lg";
  className?: string;
  placeholder?: string;
  disabled?: boolean;
}

export const Select: React.FC<SelectProps> = ({
  value,
  options,
  onChange,
  size = "md",
  className = "",
  placeholder = "",
  disabled = false,
}) => {
  const [open, setOpen] = useState(false);
  const [highlightIdx, setHighlightIdx] = useState(-1);
  const [pos, setPos] = useState<{
    left: number;
    width: number;
    top?: number;
    bottom?: number;
    maxHeight: number;
  }>({ left: 0, width: 160, top: 0, maxHeight: 240 });

  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);

  const selectedOption = options.find((o) => o.value === value);

  const updatePosition = () => {
    const el = triggerRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const spaceBelow = window.innerHeight - rect.bottom - 8;
    const spaceAbove = rect.top - 8;
    const estHeight = Math.min(240, options.length * 34 + 8);

    if (spaceBelow < estHeight && spaceAbove > spaceBelow) {
      setPos({
        left: rect.left,
        width: rect.width,
        bottom: window.innerHeight - rect.top + 4,
        maxHeight: Math.min(240, spaceAbove),
      });
    } else {
      setPos({
        left: rect.left,
        width: rect.width,
        top: rect.bottom + 4,
        maxHeight: Math.min(240, Math.max(100, spaceBelow)),
      });
    }
  };

  useEffect(() => {
    if (!open) return;
    updatePosition();
    const curIdx = options.findIndex((o) => o.value === value);
    setHighlightIdx(curIdx >= 0 ? curIdx : 0);

    const onMouseDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) return;
      setOpen(false);
    };
    const onResizeOrScroll = (e: Event) => {
      if (menuRef.current && e.target instanceof Node && menuRef.current.contains(e.target)) return;
      setOpen(false);
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        setOpen(false);
        triggerRef.current?.focus();
      } else if (e.key === "ArrowDown") {
        e.preventDefault();
        setHighlightIdx((i) => (options.length === 0 ? -1 : (i + 1) % options.length));
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        setHighlightIdx((i) => (options.length === 0 ? -1 : (i - 1 + options.length) % options.length));
      } else if (e.key === "Enter") {
        e.preventDefault();
        const opt = options[highlightIdx];
        if (opt) {
          onChange(opt.value);
          setOpen(false);
          triggerRef.current?.focus();
        }
      }
    };

    window.addEventListener("mousedown", onMouseDown);
    window.addEventListener("resize", onResizeOrScroll);
    window.addEventListener("scroll", onResizeOrScroll, true);
    window.addEventListener("keydown", onKeyDown, true);
    return () => {
      window.removeEventListener("mousedown", onMouseDown);
      window.removeEventListener("resize", onResizeOrScroll);
      window.removeEventListener("scroll", onResizeOrScroll, true);
      window.removeEventListener("keydown", onKeyDown, true);
    };
  }, [open, options, value, highlightIdx, onChange]);

  const isSm = size === "sm";
  const isLg = size === "lg";
  const triggerCls = isSm
    ? "h-7 px-2.5 text-xs rounded-md gap-1.5"
    : isLg
    ? "h-9 px-3 text-[13.5px] rounded-lg gap-2"
    : "h-8 px-3 text-[13px] rounded-lg gap-2";

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        disabled={disabled}
        onClick={() => setOpen((v) => !v)}
        className={`w-full flex items-center justify-between border outline-none transition-all cursor-pointer disabled:opacity-50 text-left ${triggerCls} ${className}`}
        style={{
          backgroundColor: isLg && !open ? "var(--bg-subtle)" : "var(--bg-surface)",
          borderColor: open ? "var(--primary)" : "var(--border-color)",
          boxShadow: open
            ? "0 0 0 3px rgba(37, 123, 255, 0.12)"
            : isLg
            ? "none"
            : "var(--shadow-card)",
          color: selectedOption ? "var(--text-primary)" : "var(--text-muted)",
        }}
      >
        <span className="truncate flex-1">{selectedOption ? selectedOption.label : placeholder}</span>
        <ChevronDown
          className={`shrink-0 opacity-55 transition-transform ${isSm ? "w-3.5 h-3.5" : "w-3.5 h-3.5"} ${
            open ? "rotate-180" : ""
          }`}
        />
      </button>

      {open &&
        createPortal(
          <div
            ref={menuRef}
            className="ftpgo-menu-enter fixed z-[100] rounded-xl border p-1 overflow-y-auto"
            style={{
              left: pos.left,
              width: Math.max(pos.width, isSm ? 128 : pos.width),
              top: pos.top,
              bottom: pos.bottom,
              maxHeight: pos.maxHeight,
              backgroundColor: "var(--bg-elevated)",
              borderColor: "var(--border-color)",
            }}
          >
            {options.map((opt, idx) => {
              const selected = opt.value === value;
              const highlighted = idx === highlightIdx;
              return (
                <button
                  key={opt.value}
                  type="button"
                  onMouseEnter={() => setHighlightIdx(idx)}
                  onClick={() => {
                    onChange(opt.value);
                    setOpen(false);
                    triggerRef.current?.focus();
                  }}
                  className={`w-full flex items-center justify-between gap-2 rounded-lg text-left cursor-pointer transition-colors ${
                    isSm ? "px-2.5 py-1.5 text-xs" : "px-2.5 py-1.5 text-[13px]"
                  }`}
                  style={{
                    backgroundColor: selected
                      ? "var(--bg-selected)"
                      : highlighted
                      ? "var(--bg-hover)"
                      : "transparent",
                    color: "var(--text-primary)",
                  }}
                >
                  <span className="truncate">{opt.label}</span>
                  {selected && (
                    <Check
                      className={`shrink-0 ${isSm ? "w-3.5 h-3.5" : "w-4 h-4"}`}
                      style={{ color: "var(--primary)" }}
                    />
                  )}
                </button>
              );
            })}
          </div>,
          document.body
        )}
    </>
  );
};
