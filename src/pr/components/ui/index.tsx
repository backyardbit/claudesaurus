import { AlertDialog } from "@base-ui/react/alert-dialog";
import { Collapsible as CollapsiblePrimitive } from "@base-ui/react/collapsible";
import { Input as InputPrimitive } from "@base-ui/react/input";
import { Menu as MenuPrimitive } from "@base-ui/react/menu";
import { Popover as PopoverPrimitive } from "@base-ui/react/popover";
import { Toast } from "@base-ui/react/toast";
import { Tooltip } from "@base-ui/react/tooltip";
import { type CxOptions, cx } from "class-variance-authority";
import {
  ArrowDownUpIcon,
  CheckIcon,
  CircleAlertIcon,
  CircleCheckIcon,
  CopyIcon,
  InfoIcon,
  LoaderCircleIcon,
  PencilIcon,
  TriangleAlertIcon,
  XIcon,
} from "lucide-react";
import * as React from "react";
import { twMerge } from "tailwind-merge";
import { prBridge } from "~/lib/prApi";

export const cn = (...inputs: CxOptions) => twMerge(cx(inputs));

export function openLink(url: string) {
  prBridge().copy(url);
  toastManager.add({ type: "success", title: "Link copied", description: url });
}

export function useCopyToClipboard(timeout = 2000) {
  const [isCopied, setIsCopied] = React.useState(false);
  const timer = React.useRef<ReturnType<typeof setTimeout> | null>(null);
  const copyToClipboard = React.useCallback(
    (value: string) => {
      if (!value) return;
      prBridge().copy(value);
      if (timer.current) clearTimeout(timer.current);
      setIsCopied(true);
      timer.current = setTimeout(() => setIsCopied(false), timeout);
    },
    [timeout],
  );
  React.useEffect(() => () => void (timer.current && clearTimeout(timer.current)), []);
  return { copyToClipboard, isCopied };
}

export const isCommentSubmitShortcut = (
  e: { key: string; metaKey: boolean; ctrlKey: boolean },
  value: string,
  pending: boolean,
) => !pending && (e.metaKey || e.ctrlKey) && e.key === "Enter" && value.trim().length > 0;

const BUTTON_BASE =
  "relative inline-flex shrink-0 cursor-pointer items-center justify-center gap-1.5 whitespace-nowrap rounded-[var(--control-radius)] border font-medium text-sm outline-none transition-shadow focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-1 focus-visible:ring-offset-background disabled:pointer-events-none disabled:opacity-64 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4";

const BUTTON_SIZES = {
  compact: "h-7 gap-1 rounded-md px-2 text-xs [&_svg:not([class*='size-'])]:size-3.5",
  default: "h-8 px-3",
  "icon-micro": "size-5 rounded-sm p-0 [&_svg:not([class*='size-'])]:size-3",
  "icon-sm": "size-7",
  "icon-xs": "size-6 [&_svg:not([class*='size-'])]:size-3.5",
  sm: "h-7 px-2.5",
  xs: "h-6 gap-1 px-2 text-xs [&_svg:not([class*='size-'])]:size-3.5",
} as const;

const BUTTON_VARIANTS = {
  default:
    "border-primary bg-primary text-primary-foreground shadow-xs [:hover,[data-pressed]]:bg-primary/90",
  destructive:
    "border-destructive bg-destructive text-primary-foreground shadow-xs [:hover,[data-pressed]]:bg-destructive/90",
  ghost: "border-transparent text-foreground [:hover,[data-pressed]]:bg-accent",
  "ghost-muted":
    "border-transparent text-muted-foreground [:hover,[data-pressed]]:bg-accent [:hover,[data-pressed]]:text-foreground",
  floating: "floating text-foreground shadow-sm [:hover,[data-pressed]]:bg-accent",
  outline:
    "border-input bg-popover text-foreground shadow-xs/5 [:hover,[data-pressed]]:bg-accent/50 dark:bg-input/32 dark:[:hover,[data-pressed]]:bg-input/64",
} as const;

type ButtonProps = React.ComponentPropsWithoutRef<"button"> & {
  variant?: keyof typeof BUTTON_VARIANTS;
  size?: keyof typeof BUTTON_SIZES;
};

export const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { className, variant = "default", size = "default", type = "button", ...props },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      className={cn(BUTTON_BASE, BUTTON_SIZES[size], BUTTON_VARIANTS[variant], className)}
      {...props}
    />
  );
});

export function TipButton({
  label,
  side,
  ...props
}: ButtonProps & { label: string; side?: Tooltip.Positioner.Props["side"] }) {
  return (
    <Tip label={label} side={side}>
      <Button aria-label={label} {...props} />
    </Tip>
  );
}

export const EditButton = ({
  label,
  className,
  onClick,
}: {
  label: string;
  className?: string;
  onClick: () => void;
}) => (
  <Button
    size="icon-xs"
    variant="ghost"
    aria-label={label}
    onClick={onClick}
    className={cn(
      "shrink-0 text-muted-foreground opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100 focus-visible:opacity-100",
      className,
    )}
  >
    <PencilIcon className="size-3" />
  </Button>
);

export const OrderToggle = ({
  order,
  noun,
  onToggle,
}: {
  order: "newest" | "oldest";
  noun: string;
  onToggle: () => void;
}) => (
  <Button
    size="xs"
    variant="ghost"
    className="h-7 shrink-0 px-2 text-[10px] text-muted-foreground"
    aria-label={order === "newest" ? `Show oldest ${noun} first` : `Show newest ${noun} first`}
    onClick={onToggle}
  >
    <ArrowDownUpIcon aria-hidden className="size-3" />
    {order === "newest" ? "Newest first" : "Oldest first"}
  </Button>
);

const FIELD_WRAP =
  "relative inline-flex w-full rounded-lg border border-input bg-card text-sm text-foreground shadow-xs/5 ring-ring/24 transition-shadow has-focus-visible:border-ring has-focus-visible:ring-[3px] has-disabled:opacity-64";

export const Input = ({
  className,
  size = "sm",
  ...props
}: Omit<InputPrimitive.Props & React.RefAttributes<HTMLInputElement>, "size"> & {
  size?: "sm" | "compact";
}) => (
  <span
    className={cn(
      FIELD_WRAP,
      "bg-background dark:bg-input/32",
      size === "compact" && "rounded-md",
      className,
    )}
  >
    <InputPrimitive
      className={cn(
        "w-full min-w-0 rounded-[inherit] px-2.5 outline-none placeholder:text-placeholder",
        size === "compact" ? "h-7 text-xs" : "h-6.5",
      )}
      {...props}
    />
  </span>
);

export const Textarea = ({
  className,
  size = "default",
  unstyled = false,
  ...props
}: React.ComponentProps<"textarea"> & { size?: "sm" | "default"; unstyled?: boolean }) => (
  <span className={cn(!unstyled && FIELD_WRAP, className) || undefined}>
    <textarea
      className={cn(
        "field-sizing-content w-full rounded-[inherit] outline-none",
        size === "sm" ? "min-h-16.5 px-2.5 py-1" : "min-h-17.5 px-3 py-1.5",
      )}
      data-slot="textarea"
      {...props}
    />
  </span>
);

export const Tip = ({
  label,
  side = "top",
  children,
}: {
  label: React.ReactNode;
  side?: Tooltip.Positioner.Props["side"];
  children: React.ReactElement;
}) => (
  <Tooltip.Root>
    <Tooltip.Trigger render={children} />
    <Tooltip.Portal>
      <Tooltip.Positioner align="center" side={side} sideOffset={4} className="z-[140]">
        <Tooltip.Popup className="max-w-xs rounded-md border bg-popover px-2 py-1 text-balance text-xs text-popover-foreground shadow-md/5">
          {label}
        </Tooltip.Popup>
      </Tooltip.Positioner>
    </Tooltip.Portal>
  </Tooltip.Root>
);

export const Popover = PopoverPrimitive.Root;
export const PopoverTrigger = PopoverPrimitive.Trigger;
export const PopoverPopup = ({
  children,
  className,
  viewportClassName,
  side = "bottom",
  align = "center",
  sideOffset = 4,
  ...props
}: PopoverPrimitive.Popup.Props & {
  viewportClassName?: string;
  side?: PopoverPrimitive.Positioner.Props["side"];
  align?: PopoverPrimitive.Positioner.Props["align"];
  sideOffset?: PopoverPrimitive.Positioner.Props["sideOffset"];
}) => (
  <PopoverPrimitive.Portal>
    <PopoverPrimitive.Positioner
      align={align}
      side={side}
      sideOffset={sideOffset}
      className="z-[130]"
    >
      <PopoverPrimitive.Popup
        className={cn(
          "floating relative rounded-lg text-popover-foreground shadow-lg outline-none",
          className,
        )}
        {...props}
      >
        <PopoverPrimitive.Viewport
          className={cn("max-h-(--available-height) overflow-y-auto p-4", viewportClassName)}
        >
          {children}
        </PopoverPrimitive.Viewport>
      </PopoverPrimitive.Popup>
    </PopoverPrimitive.Positioner>
  </PopoverPrimitive.Portal>
);

export const Menu = MenuPrimitive.Root;
export const MenuTrigger = MenuPrimitive.Trigger;
export const MenuSeparator = () => <MenuPrimitive.Separator className="mx-2 my-1 h-px bg-border" />;
export const MenuPopup = ({
  children,
  className,
  sideOffset = 4,
  align = "center",
  side = "bottom",
  ...props
}: MenuPrimitive.Popup.Props & {
  align?: MenuPrimitive.Positioner.Props["align"];
  sideOffset?: MenuPrimitive.Positioner.Props["sideOffset"];
  side?: MenuPrimitive.Positioner.Props["side"];
}) => (
  <MenuPrimitive.Portal>
    <MenuPrimitive.Positioner align={align} side={side} sideOffset={sideOffset} className="z-[130]">
      <MenuPrimitive.Popup
        className={cn("floating min-w-32 rounded-lg shadow-lg outline-none", className)}
        {...props}
      >
        <div className="max-h-(--available-height) w-full overflow-y-auto p-1">{children}</div>
      </MenuPrimitive.Popup>
    </MenuPrimitive.Positioner>
  </MenuPrimitive.Portal>
);

export const MenuItem = ({
  className,
  variant = "default",
  ...props
}: MenuPrimitive.Item.Props & { variant?: "default" | "destructive" }) => (
  <MenuPrimitive.Item
    className={cn(
      "flex min-h-7 cursor-pointer select-none items-center gap-2 rounded-sm px-2 py-1 text-sm text-foreground outline-none data-disabled:pointer-events-none data-disabled:opacity-64 data-highlighted:bg-accent data-highlighted:text-accent-foreground data-[variant=destructive]:text-destructive-foreground [&>svg]:shrink-0 [&>svg:not([class*='size-'])]:size-4",
      className,
    )}
    data-variant={variant}
    {...props}
  />
);

export const MenuDescItem = ({
  icon,
  title,
  description,
  disabled,
  onClick,
}: {
  icon: React.ReactNode;
  title: string;
  description: string;
  disabled?: boolean;
  onClick: () => void;
}) => (
  <MenuItem disabled={disabled} onClick={onClick}>
    <span className="mt-0.5 shrink-0 self-start">{icon}</span>
    <span className="flex min-w-0 flex-col">
      <span>{title}</span>
      <span className="text-xs text-muted-foreground">{description}</span>
    </span>
  </MenuItem>
);

export const Collapsible = CollapsiblePrimitive.Root;
export const CollapsibleTrigger = ({ className, ...props }: CollapsiblePrimitive.Trigger.Props) => (
  <CollapsiblePrimitive.Trigger className={cn("cursor-pointer", className)} {...props} />
);
export const CollapsiblePanel = ({ className, ...props }: CollapsiblePrimitive.Panel.Props) => (
  <CollapsiblePrimitive.Panel
    className={cn(
      "h-(--collapsible-panel-height) overflow-hidden transition-[height] duration-200 data-ending-style:h-0 data-starting-style:h-0",
      className,
    )}
    {...props}
  />
);

export const ConfirmDialog = ({
  open,
  title,
  description,
  confirmLabel,
  destructive,
  pending,
  onClose,
  onConfirm,
}: {
  open: boolean;
  title: string;
  description: string;
  confirmLabel: string;
  destructive?: boolean;
  pending: boolean;
  onClose: () => void;
  onConfirm: () => void;
}) => (
  <AlertDialog.Root open={open} onOpenChange={(next) => !next && onClose()}>
    <AlertDialog.Portal>
      <AlertDialog.Backdrop className="dialog-backdrop fixed inset-0 z-50" />
      <AlertDialog.Viewport className="fixed inset-0 z-50 grid place-items-center p-4">
        <AlertDialog.Popup className="floating flex w-full max-w-lg flex-col rounded-2xl text-popover-foreground shadow-2xl outline-none">
          <div className="flex flex-col gap-2 p-6 text-left">
            <AlertDialog.Title className="font-heading text-xl font-semibold leading-none">
              {title}
            </AlertDialog.Title>
            <AlertDialog.Description className="text-sm text-muted-foreground">
              {description}
            </AlertDialog.Description>
          </div>
          <div className="flex justify-end gap-2 rounded-b-[calc(var(--radius-2xl)-1px)] border-t bg-muted/72 px-6 py-4">
            <AlertDialog.Close render={<Button variant="outline" size="sm" />}>
              Cancel
            </AlertDialog.Close>
            <Button
              size="sm"
              variant={destructive ? "destructive" : "default"}
              disabled={pending}
              onClick={onConfirm}
            >
              {confirmLabel}
            </Button>
          </div>
        </AlertDialog.Popup>
      </AlertDialog.Viewport>
    </AlertDialog.Portal>
  </AlertDialog.Root>
);

export const toastManager = Toast.createToastManager();
const TOAST_ICONS = {
  error: CircleAlertIcon,
  info: InfoIcon,
  loading: LoaderCircleIcon,
  success: CircleCheckIcon,
  warning: TriangleAlertIcon,
} as const;

function CopyErrorButton({ text }: { text: string }) {
  const { copyToClipboard, isCopied } = useCopyToClipboard();
  return (
    <TipButton
      label={isCopied ? "Copied error" : "Copy error"}
      size="icon-micro"
      variant="ghost-muted"
      onClick={() => copyToClipboard(text)}
    >
      {isCopied ? <CheckIcon className="size-3 text-success" /> : <CopyIcon className="size-3" />}
    </TipButton>
  );
}

export const ToastProvider = ({ children }: { children: React.ReactNode }) => (
  <Toast.Provider toastManager={toastManager}>
    {children}
    <Toasts />
  </Toast.Provider>
);

function Toasts() {
  const { toasts } = Toast.useToastManager();
  return (
    <Toast.Portal>
      <Toast.Viewport className="fixed top-16 right-4 z-100 flex w-[calc(100%-2rem)] max-w-90 flex-col gap-2">
        {toasts.map((toast) => {
          const Icon = toast.type ? TOAST_ICONS[toast.type as keyof typeof TOAST_ICONS] : null;
          const copyText =
            toast.type === "error" && typeof toast.description === "string"
              ? toast.description
              : null;
          return (
            <Toast.Root
              key={toast.id}
              toast={toast}
              swipeDirection={["right", "up"]}
              className="floating relative w-full rounded-lg text-popover-foreground shadow-xl shadow-black/25 select-none"
            >
              <button
                aria-label="Dismiss notification"
                type="button"
                onClick={() => toastManager.close(toast.id)}
                className="absolute -top-1.5 -right-1.5 z-20 inline-flex size-6 cursor-pointer items-center justify-center rounded-full border border-border/60 bg-popover text-muted-foreground shadow-sm hover:text-foreground"
              >
                <XIcon className="size-3" strokeWidth={2.25} />
              </button>
              <Toast.Content className="flex items-center justify-between gap-1.5 py-3 pr-8 pl-3.5 text-sm">
                <div className="flex min-w-0 flex-1 gap-2">
                  {Icon ? (
                    <Icon className="mt-0.5 size-4 shrink-0 in-data-[type=error]:text-destructive in-data-[type=info]:text-info in-data-[type=loading]:animate-spin in-data-[type=success]:text-success in-data-[type=warning]:text-warning" />
                  ) : null}
                  <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <Toast.Title className="wrap-break-word font-medium" />
                    <Toast.Description
                      className={cn(
                        "select-text wrap-break-word text-muted-foreground",
                        copyText !== null && copyText.length >= 180 && "line-clamp-4",
                      )}
                    />
                  </div>
                </div>
                {copyText !== null ? <CopyErrorButton text={copyText} /> : null}
              </Toast.Content>
            </Toast.Root>
          );
        })}
      </Toast.Viewport>
    </Toast.Portal>
  );
}
