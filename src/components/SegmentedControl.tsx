import React from "react";

export interface SegmentedOption {
  value: string;
  label: string;
}

interface SegmentedControlProps {
  value: string;
  options: SegmentedOption[];
  onChange: (value: string) => void;
  size?: "sm" | "md";
  fullWidth?: boolean;
}

export const SegmentedControl: React.FC<SegmentedControlProps> = ({
  value,
  options,
  onChange,
  size = "md",
  fullWidth = false,
}) => {
  const isSm = size === "sm";
  return (
    <div
      className={`inline-flex items-center ${isSm ? "p-0.5 rounded-lg" : "p-1 rounded-xl"} border ${
        fullWidth ? "w-full" : ""
      }`}
      style={{
        backgroundColor: "var(--bg-subtle)",
        borderColor: "var(--border-color)",
      }}
    >
      {options.map((opt) => {
        const active = opt.value === value;
        return (
          <button
            key={opt.value}
            type="button"
            onClick={() => onChange(opt.value)}
            className={`${fullWidth ? "flex-1" : ""} ${
              isSm ? "px-2.5 h-7 text-xs rounded-md" : "px-3.5 h-8 text-[13px] rounded-lg"
            } font-medium transition-all cursor-pointer whitespace-nowrap`}
            style={{
              backgroundColor: active ? "var(--bg-surface)" : "transparent",
              color: active ? "var(--text-primary)" : "var(--text-secondary)",
              boxShadow: active ? "var(--shadow-card)" : "none",
            }}
          >
            {opt.label}
          </button>
        );
      })}
    </div>
  );
};
