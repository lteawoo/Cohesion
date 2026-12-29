import { act, render } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { FileNode } from "@/features/browse/types";
import { useBrowseStore } from "@/stores/browseStore";
import { useSpaceStore } from "@/stores/spaceStore";
import SpaceNavigation from "./SpaceNavigation";

const alpha = { id: 1, space_name: "Alpha workspace", can_write_files: false };
const beta = { id: 2, space_name: "Beta workspace", can_write_files: true };
const parentName = "Research #1";
const currentName = "FolderWithAVeryLongNameAndNoSeparatorsVeryFirstVersion";
const childName = "FolderWithAVeryLongNameAndNoSeparatorsVeryLastVersion";
const currentPath = `${parentName}/${currentName}`;
const originalFetchSpaceContents = useBrowseStore.getState().fetchSpaceContents;

function createNode(name: string, isDir = true): FileNode {
  return { name, path: `${currentPath}/${name}`, isDir, size: 0, modTime: "" };
}

describe("SpaceNavigation", () => {
  beforeEach(() => {
    useSpaceStore.setState({ spaces: [alpha, beta], error: null, isLoading: false });
    useBrowseStore.getState().clearContent();
    useBrowseStore.setState({
      selectedSpace: alpha,
      selectedPath: currentPath,
      content: [createNode(childName), createNode("File.txt", false)],
      fetchSpaceContents: originalFetchSpaceContents,
    });
  });

  it("shows the parent, current folder and immediate child folders in document order", async () => {
    const user = userEvent.setup();
    const view = render(<SpaceNavigation isBrowsing onSelect={vi.fn()} />);

    const parent = view.getByRole("button", { name: `상위 폴더: ${parentName}` });
    const current = view.getByRole("group", { name: `현재 폴더: ${currentName}` });
    const child = view.getByRole("button", { name: childName });
    expect(parent.compareDocumentPosition(current) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(current.compareDocumentPosition(child) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(current.getAttribute("aria-current")).toBe("location");
    expect(view.getByRole("button", { name: alpha.space_name })).toBeTruthy();
    expect(parent.textContent).toBe(`..${parentName}`);
    expect(view.getByRole("button", { name: beta.space_name })).toBeTruthy();
    expect(view.queryByText("File.txt")).toBeNull();
    expect(view.queryByRole("button", { name: /스페이스 관리/ })).toBeNull();

    current.focus();
    await user.tab();
    expect(document.activeElement).toBe(child);
    await user.tab({ shift: true });
    expect(document.activeElement).toBe(parent);
  });

  it("uses the space title as the current location at the root and opens its child by name", async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    useBrowseStore.setState({ selectedPath: "", content: [{ ...createNode(childName), path: childName }] });
    const view = render(<SpaceNavigation isBrowsing onSelect={onSelect} />);

    const root = view.getByRole("button", { name: alpha.space_name });
    const child = view.getByRole("button", { name: childName });
    expect(root.getAttribute("aria-current")).toBe("location");
    expect(root.compareDocumentPosition(child) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(view.queryByRole("group", { name: /현재 폴더/ })).toBeNull();
    expect(view.queryByRole("button", { name: /상위 폴더/ })).toBeNull();
    await user.click(child);
    expect(onSelect).toHaveBeenCalledWith(childName, alpha);
  });

  it("navigates one level at a time and restores keyboard focus as folder rows change", async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn(useBrowseStore.getState().setPath);
    const view = render(<SpaceNavigation isBrowsing onSelect={onSelect} />);

    view.getByRole("button", { name: childName }).focus();
    await user.keyboard("{Enter}");
    expect(onSelect).toHaveBeenLastCalledWith(`${currentPath}/${childName}`, alpha);
    expect(document.activeElement).toBe(view.getByRole("group", { name: `현재 폴더: ${childName}` }));

    for (const name of [currentName, parentName, alpha.space_name]) {
      await user.tab({ shift: true });
      expect(document.activeElement).toBe(view.getByRole("button", { name: `상위 폴더: ${name}` }));
      await user.keyboard(" ");
    }
    const root = view.getByRole("button", { name: alpha.space_name });
    expect(onSelect).toHaveBeenLastCalledWith("", alpha);
    expect(document.activeElement).toBe(root);
    expect(root.getAttribute("aria-current")).toBe("location");
    expect(view.queryByRole("button", { name: /상위 폴더/ })).toBeNull();
  });

  it("keeps space roots available at other routes and drops details as soon as a space is inaccessible", async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    const view = render(<SpaceNavigation isBrowsing={false} onSelect={onSelect} />);

    expect(view.queryByRole("button", { name: childName })).toBeNull();
    await user.click(view.getByRole("button", { name: beta.space_name }));
    expect(onSelect).toHaveBeenCalledWith("", beta);

    view.rerender(<SpaceNavigation isBrowsing onSelect={onSelect} />);
    expect(view.getByRole("button", { name: childName })).toBeTruthy();
    act(() => useSpaceStore.setState({ spaces: [beta] }));
    expect(view.queryByRole("button", { name: childName })).toBeNull();
    expect(view.queryByRole("button", { name: alpha.space_name })).toBeNull();
  });

  it("shows an error in place of stale children and retries the selected path", async () => {
    const user = userEvent.setup();
    const fetchSpaceContents = vi.fn().mockResolvedValue(undefined);
    useBrowseStore.setState({ error: new Error("Failed to load"), fetchSpaceContents });
    const view = render(<SpaceNavigation isBrowsing onSelect={vi.fn()} />);

    expect(view.queryByRole("button", { name: childName })).toBeNull();
    expect(view.getByRole("status").textContent).toBe("하위 폴더를 불러오지 못했습니다.");
    await user.click(view.getByRole("button", { name: "다시 시도" }));
    expect(fetchSpaceContents).toHaveBeenCalledWith(alpha.id, currentPath);
  });

  it.each(["right click", "Shift+F10"])("opens authorized space actions from %s", async (activation: string) => {
    const user = userEvent.setup();
    const onManage = vi.fn();
    const view = render(<SpaceNavigation isBrowsing onSelect={vi.fn()} onManage={onManage} />);

    const root = view.getByRole("button", { name: alpha.space_name });
    if (activation === "right click") {
      act(() => {
        root.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true }));
      });
    } else {
      root.focus();
      await user.keyboard("{Shift>}{F10}{/Shift}");
    }
    const manage = view.getByRole("button", { name: alpha.space_name + " 스페이스 관리" });
    expect(document.activeElement).toBe(manage);
    await user.keyboard("{Enter}");
    expect(onManage).toHaveBeenCalledWith(alpha);
  });
});
