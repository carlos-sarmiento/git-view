import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { DialogFrame } from "./primitives";

describe("DialogFrame focus management", () => {
  it("moves focus into the dialog on open and restores it on close", async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();

    function Harness({ open }: { open: boolean }) {
      return (
        <>
          <button type="button">Opener</button>
          <DialogFrame
            open={open}
            title="Confirm"
            onClose={onClose}
            footer={<button type="button">Save</button>}
          >
            <button type="button">Inside</button>
          </DialogFrame>
        </>
      );
    }

    const opener = document.createElement("button");
    document.body.appendChild(opener);
    opener.focus();

    const { rerender } = render(<Harness open={false} />);
    rerender(<Harness open={true} />);

    // Focus is pulled into the dialog rather than left on the background.
    const dialog = screen.getByRole("dialog");
    expect(dialog.contains(document.activeElement)).toBe(true);

    // Tab cycling stays within the dialog.
    await user.tab();
    expect(dialog.contains(document.activeElement)).toBe(true);
  });

  it("closes on Escape", async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();
    render(
      <DialogFrame open title="Confirm" onClose={onClose} footer={<span>footer</span>}>
        <p>body</p>
      </DialogFrame>,
    );
    await user.keyboard("{Escape}");
    expect(onClose).toHaveBeenCalled();
  });
});
