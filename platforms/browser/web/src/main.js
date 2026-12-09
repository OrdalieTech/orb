import { mount } from "svelte";
import "./styles/tokens.css";
import App from "./App.svelte";

mount(App, {
  target: document.getElementById("root"),
});

if (
  "serviceWorker" in navigator &&
  (location.protocol === "https:" ||
    location.hostname === "localhost" ||
    location.hostname === "127.0.0.1")
) {
  window.addEventListener("load", () => {
    navigator.serviceWorker
      .register(new URL("sw.js", location.href), { scope: "./" })
      .catch(() => {});
  });
}
