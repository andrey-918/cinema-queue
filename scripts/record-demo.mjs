import { mkdir, rename, unlink } from "node:fs/promises";
import path from "node:path";
import { chromium } from "playwright";

const baseURL = process.env.BASE_URL ?? "http://localhost:8080";
const videoDir = path.resolve(process.env.VIDEO_DIR ?? "recordings");
const videoPath = path.join(videoDir, "cinema-queue-demo.webm");
const demoEmail = process.env.DEMO_EMAIL ?? "ivan@test.ru";
const demoPassword = process.env.DEMO_PASSWORD ?? "CinemaDemo-2026!";

await mkdir(videoDir, { recursive: true });

const browser = await chromium.launch({ headless: true });
const context = await browser.newContext({
  viewport: { width: 1440, height: 1000 },
  recordVideo: {
    dir: videoDir,
    size: { width: 1440, height: 1000 },
  },
});
const page = await context.newPage();
let recordingSucceeded = false;
let cursorPosition = { x: 30, y: 30 };

async function showCursor() {
  await page.evaluate(() => {
    const style = document.createElement("style");
    style.textContent = `
      #demo-cursor {
        position: fixed;
        z-index: 2147483647;
        left: 0;
        top: 0;
        width: 34px;
        height: 34px;
        box-sizing: border-box;
        border: 2px solid white;
        border-radius: 50%;
        background: rgba(255, 190, 65, 0.45);
        box-shadow: 0 0 0 4px rgba(255, 160, 35, 0.35), 0 2px 8px #000;
        pointer-events: none;
        opacity: 0;
        transform: translate(-50%, -50%) scale(1);
        transition: left 30ms ease-out, top 30ms ease-out, opacity 120ms ease;
      }
      #demo-cursor.visible { opacity: 1; }
      #demo-cursor.clicked { animation: demo-cursor-click 420ms ease-out; }
      @keyframes demo-cursor-click {
        0% { transform: translate(-50%, -50%) scale(0.7); }
        55% { transform: translate(-50%, -50%) scale(1.35); }
        100% { transform: translate(-50%, -50%) scale(1); }
      }
    `;
    document.head.append(style);

    const cursor = document.createElement("div");
    cursor.id = "demo-cursor";
    document.body.append(cursor);
    document.addEventListener("pointermove", (event) => {
      cursor.style.left = `${event.clientX}px`;
      cursor.style.top = `${event.clientY}px`;
      cursor.classList.add("visible");
      cursorPosition = { x: event.clientX, y: event.clientY };
    });
    document.addEventListener("click", () => {
      cursor.classList.remove("clicked");
      void cursor.offsetWidth;
      cursor.classList.add("clicked");
    });
  });
}

async function pause(duration) {
  await page.waitForTimeout(duration);
}

async function moveTo(locator) {
  await locator.scrollIntoViewIfNeeded();
  const bounds = await locator.boundingBox();
  if (!bounds) throw new Error("Cannot show cursor: target is not visible");
  const start = cursorPosition;
  const end = { x: bounds.x + bounds.width / 2, y: bounds.y + bounds.height / 2 };
  const distance = Math.hypot(end.x - start.x, end.y - start.y);
  const steps = Math.max(8, Math.min(24, Math.round(distance / 45)));
  await page.mouse.move(end.x, end.y, { steps });
  await pause(100);
}

async function click(locator) {
  await moveTo(locator);
  const bounds = await locator.boundingBox();
  if (!bounds) throw new Error("Cannot click: target is not visible");
  await page.mouse.click(bounds.x + bounds.width / 2, bounds.y + bounds.height / 2, {
    delay: 90,
  });
  await pause(650);
}

async function type(locator, text) {
  await moveTo(locator);
  const bounds = await locator.boundingBox();
  if (!bounds) throw new Error("Cannot type: target is not visible");
  await page.mouse.click(bounds.x + bounds.width / 2, bounds.y + bounds.height / 2, {
    delay: 80,
  });
  await locator.fill("");
  await locator.pressSequentially(text, { delay: 40 });
  await pause(200);
}

try {
  await page.goto(baseURL, { waitUntil: "networkidle" });
  await showCursor();
  await pause(650);
  await click(page.getByRole("button", { name: /Продолжить без аккаунта/ }));
  await page.locator("#catalogHeading").waitFor({ state: "visible" });
  await pause(700);

  await click(page.locator(".movie-card").first());
  await page.locator("#mainContent").waitFor({ state: "visible" });
  await pause(700);
  await click(page.locator(".seat:not(:disabled)").first());
  await page.locator("#guestContactForm").waitFor({ state: "visible" });
  await type(page.locator("#guestName"), "Демо-покупатель");
  await type(page.locator("#guestEmail"), demoEmail);
  await click(page.locator("#btnConfirm"));
  await page.getByText(/Билет оформлен!/).waitFor({ state: "visible" });
  await pause(800);

  await click(page.locator("#authToggle"));
  await page.locator("#authPanel").waitFor({ state: "visible" });
  await type(page.locator('#authForm input[name="email"]'), demoEmail);
  await type(page.locator('#authForm input[name="password"]'), demoPassword);
  await click(page.locator("#authSubmit"));
  await page.waitForFunction(
    () =>
      !document.querySelector("#ticketsToggle").hidden ||
      document.querySelector("#authMessage").textContent.trim() !== "",
    null,
    { timeout: 15000 },
  );
  if (!(await page.locator("#ticketsToggle").isVisible())) {
    await click(page.locator("#authModeToggle"));
    await type(page.locator("#authNameField input"), "Демо-покупатель");
    await click(page.locator("#authSubmit"));
  }
  await page.locator("#ticketsToggle").waitFor({ state: "visible" });
  await pause(700);
  await click(page.locator("#accountToggle"));
  await page.locator("#accountPanel").waitFor({ state: "visible" });
  await type(page.locator('#profileForm input[name="name"]'), "Иван");
  await click(page.locator('#profileForm button[type="submit"]'));
  await page.getByText("Данные аккаунта сохранены").waitFor({ state: "visible" });
  await pause(700);
  await click(page.locator("#accountToggle"));
  await click(page.locator("#ticketsToggle"));
  await page.locator(".ticket-item").first().waitFor({ state: "visible" });
  await pause(700);
  await click(page.locator(".ticket-item").first());
  await page.locator("#ticketDetail").waitFor({ state: "visible" });
  await page.locator(".ticket-qr-frame img").evaluate(async (img) => {
    if (!img.complete) {
      await new Promise((resolve, reject) => {
        img.addEventListener("load", resolve, { once: true });
        img.addEventListener("error", reject, { once: true });
      });
    }
    if (img.naturalWidth === 0) throw new Error("Telegram QR image failed to load");
  });
  await pause(1600);
  recordingSucceeded = true;
} catch (error) {
  console.error(`Demo recording failed: ${error.message}`);
  throw error;
} finally {
  const video = page.video();
  await page.close();
  await context.close();
  await browser.close();
  if (video) {
    const recordedPath = await video.path();
    if (recordingSucceeded) {
      await rename(recordedPath, videoPath);
    } else {
      await unlink(recordedPath);
    }
  }
}

console.log(`Demo video saved to ${videoPath}`);
console.log(`Demo account email: ${demoEmail}`);
console.log(`Demo account password: ${demoPassword}`);
