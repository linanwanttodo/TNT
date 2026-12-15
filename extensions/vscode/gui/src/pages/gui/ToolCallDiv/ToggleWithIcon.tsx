import { ChevronRightIcon } from "@heroicons/react/24/outline";
import { ComponentType } from "react";

interface ToggleWithIconProps {
  icon?: ComponentType<React.SVGProps<SVGSVGElement>>;
  isToggleable?: boolean;
  open?: boolean;
  onClick?: () => void;
  className?: string;
  isClickable?: boolean;
}

export function ToggleWithIcon({
  icon: Icon,
  isToggleable = false,
  open = false,
  onClick,
  className = "",
  isClickable = false,
}: ToggleWithIconProps) {
  const showChevron = isToggleable;

  function handleClick() {
    if ((isToggleable || isClickable) && onClick) {
      onClick();
    }
  }

  if (!Icon && !isToggleable) {
    return null;
  }

  return (
    <div
      className={`flex flex-shrink-0 flex-row items-center justify-center gap-1 ${className}`}
      onClick={isToggleable || isClickable ? handleClick : undefined}
    >
      {Icon && <Icon className="text-description h-3.5 w-3.5" />}
      {showChevron && (
        <ChevronRightIcon
          className={`text-description h-3.5 w-3.5 transition-transform duration-200 ease-in-out ${
            open ? "rotate-90" : "rotate-0"
          }`}
        />
      )}
    </div>
  );
}
