import "virtual:tokens.css";
import "./app.css";
// After app.css, so the phone layout's rules win over the desktop ones.
import "./design/layout.css";
import { mount } from "svelte";
import App from "./App.svelte";

mount(App, { target: document.getElementById("app")! });
