// The brand mark on its own, pointing up. Rotate it with CSS.
export default function Plane({ size = 18, className }: { size?: number; className?: string }) {
  return (
    <svg className={className} width={size} height={size} viewBox="0 0 32 32" fill="currentColor" aria-hidden="true">
      <path d="M6 27 L16 4 L26 27 L16 21 Z" />
    </svg>
  );
}
