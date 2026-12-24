import { TNT_SIGNET_PATH } from "../icons/tntMark";

interface TntSignetProps {
  /** Height of the signet in pixels */
  height?: number;
  /** Width of the signet in pixels */
  width?: number;
  /** Additional CSS classes to apply to the SVG */
  className?: string;
}

/**
 * The TNT signet/logo symbol without text
 */
export default function TntSignet({
  height = 103,
  width = 107,
  className = "",
}: TntSignetProps) {
  return (
    <svg
      width={width}
      height={height}
      viewBox="0 0 106.67 103.11"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      className={className}
    >
      <path d={TNT_SIGNET_PATH} fill="currentColor" />
    </svg>
  );
}
