import { describe, expect, it } from "vitest";
import { decide, desktopApp, desktopHref, editorHref, editorMessage, officeKind, presence, viewers, type Opening } from "./opening";

const kind = (how: "ask" | "browser" | "desktop") => ({ how, default: how, own: false });
const settings = (how: "ask" | "browser" | "desktop", editor = true): Opening => ({ word: kind(how), excel: kind(how), powerpoint: kind(how), choose: true, editor });
const file = (name: string, x: { lockedBy?: string; inBrowser?: boolean } = {}) => ({ name, dir: false, ...x });

describe("opening", () => {
  it("knows the kinds of Office file and the files only a desktop program opens", () => {
    expect(officeKind("Offer.DOCX")).toBe("word");
    expect(officeKind("budget.ods")).toBe("excel");
    expect(officeKind("deck.pptx")).toBe("powerpoint");
    expect(officeKind("plan.pdf")).toBeNull();
    expect(desktopApp("planning-phase-2.mpp")?.app).toBe("Project");
    expect(desktopHref("/Projects/planning.mpp", "https://f.test")).toBe("ms-project:ofe|u|https://f.test/dav/drive/Projects/planning.mpp");
    expect(desktopHref("/Projects/a b.docx", "https://f.test")).toBe("ms-word:ofe|u|https://f.test/dav/drive/Projects/a%20b.docx");
    expect(editorHref("/Projects/Havenkwartier/offer 2.docx")).toBe("/document/Projects/Havenkwartier/offer%202.docx");
  });

  it("decides a click by the person's choice for the kind", () => {
    expect(decide(file("a.docx"), settings("ask"), "noor@x.test", false)).toEqual({ act: "ask", stage: "choice" });
    expect(decide(file("a.docx"), settings("browser"), "noor@x.test", false)).toEqual({ act: "browser" });
    expect(decide(file("a.docx"), settings("desktop"), "noor@x.test", false)).toEqual({ act: "desktop" });
    expect(decide(file("a.pdf"), settings("browser"), "noor@x.test", false)).toEqual({ act: "preview" });
    expect(decide(file("a.mpp"), settings("browser"), "noor@x.test", false)).toEqual({ act: "ask", stage: "cantedit" });
  });

  it("asks when someone has the file open in Word, and joins when someone edits it in the browser", () => {
    expect(decide(file("a.docx", { lockedBy: "femke@x.test" }), settings("browser"), "noor@x.test", false)).toEqual({ act: "ask", stage: "locked" });
    expect(decide(file("a.docx", { lockedBy: "daan@x.test", inBrowser: true }), settings("browser"), "noor@x.test", false)).toEqual({ act: "browser" });
    // Your own Word lock is yours: the file opens as you chose.
    expect(decide(file("a.docx", { lockedBy: "Noor@x.test" }), settings("browser"), "noor@x.test", false)).toEqual({ act: "browser" });
  });

  it("goes to the desktop program without the editor, or asks between it and a download", () => {
    expect(decide(file("a.docx"), settings("browser", false), "noor@x.test", false)).toEqual({ act: "ask", stage: "noeditor" });
    expect(decide(file("a.docx"), settings("desktop", false), "noor@x.test", false)).toEqual({ act: "desktop" });
    expect(decide(file("a.docx"), null, "noor@x.test", false)).toEqual({ act: "ask", stage: "noeditor" });
  });

  it("on a phone asks between the browser and a download, unless the phone remembers the browser", () => {
    expect(decide(file("a.docx"), settings("desktop"), "noor@x.test", true)).toEqual({ act: "ask", stage: "choice" });
    expect(decide(file("a.docx"), settings("desktop"), "noor@x.test", true, { word: "browser" })).toEqual({ act: "browser" });
    expect(decide(file("a.xlsx"), settings("desktop"), "noor@x.test", true, { word: "browser" })).toEqual({ act: "ask", stage: "choice" });
    expect(decide(file("a.mpp"), settings("desktop"), "noor@x.test", true)).toEqual({ act: "preview" });
  });

  it("reads the editor's messages and who is in the document", () => {
    expect(editorMessage('{"MessageId":"Doc_ModifiedStatus","Values":{"Modified":true}}')).toEqual({ id: "Doc_ModifiedStatus", values: { Modified: true } });
    expect(editorMessage({ MessageId: "App_LoadingStatus" })).toEqual({ id: "App_LoadingStatus", values: {} });
    expect(editorMessage("not json")).toBeNull();
    expect(editorMessage({ other: 1 })).toBeNull();
    expect(viewers([{ ViewId: 1, UserName: "Noor Bakker", IsCurrentView: true }, { ViewId: 2, UserName: "Daan Mulder" }])).toEqual([
      { id: "1", name: "Noor Bakker", self: true },
      { id: "2", name: "Daan Mulder", self: false },
    ]);
    expect(presence([])).toBe("Only you are in it");
    expect(presence(["Daan Mulder"])).toBe("Daan Mulder is editing with you");
    expect(presence(["Femke Hoogland", "Daan Mulder"])).toBe("Femke Hoogland and Daan Mulder are in it");
  });
});
