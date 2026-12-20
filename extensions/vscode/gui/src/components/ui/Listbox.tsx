import {
  ListboxButton as HLButton,
  ListboxOption as HLOption,
  ListboxOptions as HLOptions,
  Listbox,
} from "@headlessui/react";
import * as React from "react";
import { defaultBorderRadius } from "..";
import { cn } from "../../util/cn";
import { FontSizeModifier, useFontSize } from "./font";

/**
 * "agent" controls (mode/model pills, agent popovers) define their own
 * surface, radius, type and hover in agent-pane.css; the generic
 * defaults would paint over them. Callers opt in explicitly with
 * `variant="agent"` — this used to be sniffed from
 * `className.includes("agent-")`, which silently flipped styling for
 * any unrelated class containing that substring and broke the moment a
 * class was renamed.
 */
export type ListboxVariant = "default" | "agent";

type ListboxButtonProps = React.ComponentProps<typeof HLButton> & {
  fontSizeModifier?: FontSizeModifier;
  variant?: ListboxVariant;
};

const ListboxButton = React.forwardRef<HTMLButtonElement, ListboxButtonProps>(
  ({ fontSizeModifier = -3, variant = "default", ...props }, ref) => {
    const fontSize = useFontSize(fontSizeModifier);
    const agentStyled = variant === "agent";
    return (
      <HLButton
        ref={ref}
        data-variant={variant}
        {...props}
        className={cn(
          !agentStyled &&
            "bg-vsc-input-background text-vsc-foreground border-border m-0 flex flex-1 cursor-pointer flex-row items-center gap-1 border border-solid px-1 py-0.5 text-left transition-colors duration-200",
          props.className,
        )}
        style={
          agentStyled
            ? props.style
            : {
                fontSize,
                borderRadius: defaultBorderRadius,
                ...props.style,
              }
        }
      />
    );
  },
);

type ListboxOptionsProps = React.ComponentProps<typeof HLOptions> & {
  fontSizeModifier?: FontSizeModifier;
  variant?: ListboxVariant;
};
const ListboxOptions = React.forwardRef<HTMLUListElement, ListboxOptionsProps>(
  ({ fontSizeModifier = -3, variant = "default", ...props }, ref) => {
    const fontSize = useFontSize(fontSizeModifier);
    const agentStyled = variant === "agent";
    return (
      <HLOptions
        ref={ref}
        anchor={"bottom start"}
        data-variant={variant}
        {...props}
        className={cn(
          "flex w-max max-w-[400px] flex-col overflow-auto",
          !agentStyled &&
            "min-w-[160px] bg-[color:var(--tnt-bg-elevated)] p-1 shadow-[var(--tnt-shadow-popup)]",
          props.className,
        )}
        style={{
          ...(agentStyled
            ? {}
            : {
                border: `1px solid var(--tnt-stroke-secondary)`,
                fontSize,
                borderRadius: "var(--tnt-radius-xl)",
              }),
          zIndex: 200000,
          ...props.style,
        }}
      />
    );
  },
);

type ListboxOptionProps = React.ComponentProps<typeof HLOption> & {
  fontSizeModifier?: FontSizeModifier;
  variant?: ListboxVariant;
};
const ListboxOption = React.forwardRef<HTMLLIElement, ListboxOptionProps>(
  ({ fontSizeModifier = -3, variant = "default", ...props }, ref) => {
    const fontSize = useFontSize(fontSizeModifier);
    const agentStyled = variant === "agent";
    return (
      <HLOption
        ref={ref}
        data-variant={variant}
        {...props}
        className={cn(
          "flex select-none flex-row items-center",
          !agentStyled && "text-foreground justify-between px-2 py-1",
          props.disabled
            ? "opacity-50"
            : agentStyled
              ? // Hover belongs to .agent-menu-item in agent-pane.css;
                // the generic hover background fought it.
                "cursor-pointer opacity-100"
              : "hover:text-foreground cursor-pointer opacity-100 hover:bg-[color:var(--tnt-bg-quaternary)]",
          props.className,
        )}
        style={
          agentStyled
            ? props.style
            : {
                fontSize,
                borderRadius: "var(--tnt-radius-base)",
                ...props.style,
              }
        }
      />
    );
  },
);

export { Listbox, ListboxButton, ListboxOption, ListboxOptions };
