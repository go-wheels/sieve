export const styles = `
.sieve-slider {width:100%;max-width:360px;box-sizing:border-box;padding:12px;border:1px solid #d9dfd8;border-radius:14px;background:#fff;color:#213c35;font:14px/1.5 "DM Sans",system-ui,sans-serif;text-align:left;color-scheme:light}
.sieve-scene {position:relative;height:0;overflow:hidden;border-radius:7px;background:#e4e9e2;isolation:isolate}
.sieve-land,.sieve-piece {position:absolute;display:block;-webkit-user-select:none;user-select:none;pointer-events:none;max-width:none}
.sieve-land {top:0;left:0;width:100%;height:100%}.sieve-piece {filter:drop-shadow(0 1px 2px rgba(22,44,48,.5))}
.sieve-rail {position:relative;text-align:center;line-height:44px;height:44px;margin-top:10px;border-radius:8px;background:#ecf0ea;color:#52665d;-webkit-user-select:none;user-select:none}
@media (prefers-reduced-motion:no-preference) and (forced-colors:none) {
  @supports (background-clip:text) {
    .sieve-hint {
      background:linear-gradient(105deg,#142f25 40%,#5c7164 48%,#5c7164 52%,#142f25 60%) 100% 50% / 260% 100% no-repeat;
      background-clip:text;color:transparent;
      animation:sieve-hint-sweep 2.6s ease-in-out infinite;
    }
  }
}
@keyframes sieve-hint-sweep {
  from {background-position-x:100%}
  65%,100% {background-position-x:0%}
}
.sieve-thumb {position:absolute;top:0;width:44px;height:44px;display:flex;align-items:center;justify-content:center;box-sizing:border-box;padding:0;border:0;border-radius:8px;background:#25584c;color:white;cursor:grab;touch-action:none}
.sieve-thumb:active {cursor:grabbing}.sieve-thumb:disabled {cursor:default;background:#617a6f}
.sieve-footer {display:flex;justify-content:space-between;align-items:center;margin-top:6px;min-height:32px;font-size:13px}
.sieve-refresh {flex-shrink:0;margin-left:6px;background:none;border:0;color:#24594c;font:inherit;text-decoration:underline;text-underline-offset:3px;cursor:pointer;min-height:32px}
.sieve-slider button:focus-visible {outline:3px solid #236baf;outline-offset:2px}
`;

