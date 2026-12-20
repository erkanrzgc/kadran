// scripts/taksimat.py üretir. Kenar çubuğunda 200 px altındaki dolu sürüm kullanılır.
export function BrandWordmark({ label }: { label: string }) {
  return (
    <svg className="marka" role="img" aria-label={label} data-testid="brand-logo"
      viewBox="0 0 777.6 100" fill="currentColor" fillRule="evenodd">
      <path transform="translate(0 0)" d="M0 0L33.6 0L33.6 27L58.6 0L101.6 0L62.2 42.4L105.6 100L62.6 100L33.6 61.5L33.6 100L0 100Z"/>
      <path transform="translate(126 0)" d="M0 100L42 0L75.6 0L117.6 100L80.8 100L58.8 47.62L36.8 100Z"/>
      <path transform="translate(270 0)" d="M0 0H55.6A50 50 0 0 1 55.6 100H0ZM33.6 25H50A22 25 0 0 1 50 75H33.6Z"/>
      <path transform="translate(402 0)" d="M0 0H67.6A33 33 0 0 1 77 64.63L105.6 100H63.6L34.8 66H33.6V100H0ZM33.6 20H54A13 13 0 0 1 54 46H33.6Z"/>
      <path transform="translate(528 0)" d="M0 100L42 0L75.6 0L117.6 100L80.8 100L58.8 47.62L36.8 100Z"/>
      <path transform="translate(672 0)" d="M0 0L39 0L72 49.5L72 0L105.6 0L105.6 100L66.6 100L33.6 50.5L33.6 100L0 100Z"/>
    </svg>
  );
}
