import { createRef } from "react";
import { createRoot } from "react-dom/client";
import { SliderCaptcha, type SliderCaptchaHandle, type SliderCaptchaProps } from "./SliderCaptcha";
export { createClient } from "./client";

/** Mount the widget in a host element. Call unmount when the host removes it. */
export function mount(element: Element, options: Omit<SliderCaptchaProps, "ref">) {
  const root = createRoot(element);
  const ref = createRef<SliderCaptchaHandle>();
  root.render(<SliderCaptcha {...options} ref={ref} />);
  return {
    reset() { ref.current?.reset(); },
    unmount() { root.unmount(); },
  };
}

