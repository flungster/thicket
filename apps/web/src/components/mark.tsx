/**
 * The Thicket mark (docs/design/v1.2/mark.svg): the favicon, the sidebar and
 * the space home (FE§4). Inlined as JSX so it renders without an image
 * request and takes its size from the caller.
 */
export function Mark({ className }: { className?: string }) {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32" className={className} aria-hidden>
      <rect width="32" height="32" rx="7" fill="#2f6d38" />
      <path
        d="M8.5 4H19.5L27 11.5V25.5Q27 28 24.5 28H7.5Q5 28 5 25.5V6.5Q5 4 7.5 4Z"
        fill="#f4f1e8"
      />
      <path d="M19.5 4V9.5Q19.5 11.5 21.5 11.5H27Z" fill="#b9cdb4" />
      <path
        transform="translate(16 24)"
        d="M0 0C3.9 -3.625 3.9 -10.875 0 -14.5C-3.9 -10.875 -3.9 -3.625 0 0Z"
        fill="#2f6d38"
      />
      <path
        transform="translate(14.6 24.4) rotate(-52)"
        d="M0 0C3 -2.5 3 -7.5 0 -10C-3 -7.5 -3 -2.5 0 0Z"
        fill="#2f6d38"
      />
      <path
        transform="translate(17.4 24.4) rotate(52)"
        d="M0 0C3 -2.5 3 -7.5 0 -10C-3 -7.5 -3 -2.5 0 0Z"
        fill="#2f6d38"
      />
    </svg>
  )
}
