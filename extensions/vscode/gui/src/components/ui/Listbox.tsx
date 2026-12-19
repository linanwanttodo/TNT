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

type ListboxButtonProps = React.ComponentProps<typeof HLButton> & {
  fontSizeModifier?: FontSizeModifier;
};

const ListboxButton = React.forwardRef<HTMLButtonElement, ListboxButtonProps>(
  ({ fontSizeModifier = -3, ...props }, ref) => {
    const fontSize = useFontSize(fontSizeModifier);
    // Agent-pane controls (mode/model pills) define their own surface,
    // radius and type in agent-pane.css; the generic defaults here would
    // paint over them (inline radius + input background).
    const agentStyled =
      typeof props.className === "string" &&
      props.className.includes("agent-");
    return (
      <HLButton
        ref={ref}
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
};
const ListboxOptions = React.forwardRef<HTMLUListElement, ListboxOptionsProps>(
  ({ fontSizeModifier = -3, ...props }, ref) => {
    const fontSize = useFontSize(fontSizeModifier);
    const agentStyled =
      typeof props.className === "string" &&
      props.className.includes("agent-");
    return (
      <HLOptions
        ref={ref}
        anchor={"bottom start"}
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
};
const ListboxOption = React.forwardRef<HTMLLIElement, ListboxOptionProps>(
  ({ fontSizeModifier = -3, ...props }, ref) => {
    const fontSize = useFontSize(fontSizeModifier);
    const agentStyled =
      typeof props.className === "string" &&
      props.className.includes("agent-");
    return (
      <HLOption
        ref={ref}
        {...props}
        className={cn(
          "flex select-none flex-row items-center",
          !agentStyled && "text-foreground justify-between px-2 py-1",
          props.disabled
            ? "opacity-50"
            : "cursor-pointer opacity-100 hover:bg-[color:var(--tnt-bg-quaternary)]",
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
