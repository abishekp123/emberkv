import {
  createContext,
  useCallback,
  useContext,
  useRef,
  useState,
  type ReactNode,
  type ComponentProps,
} from "react";
import { AlertCircle, Copy, Loader2, RotateCw } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { Encoding } from "@/lib/bytes";

interface ConfirmOptions {
  title: string;
  description: string;
  action?: string;
  destructive?: boolean;
}
const ConfirmContext = createContext<
  (options: ConfirmOptions) => Promise<boolean>
>(async () => false);
export function ConfirmProvider({ children }: { children: ReactNode }) {
  const [options, setOptions] = useState<ConfirmOptions | null>(null);
  const resolve = useRef<((value: boolean) => void) | null>(null);
  const returnFocus = useRef<HTMLElement | null>(null);
  const confirm = useCallback(
    (value: ConfirmOptions) =>
      new Promise<boolean>((done) => {
        if (resolve.current) {
          done(false);
          return;
        }
        resolve.current = done;
        returnFocus.current =
          document.activeElement instanceof HTMLElement
            ? document.activeElement
            : null;
        setOptions(value);
      }),
    [],
  );
  function finish(value: boolean) {
    resolve.current?.(value);
    resolve.current = null;
    setOptions(null);
  }
  return (
    <ConfirmContext.Provider value={confirm}>
      {children}
      <AlertDialog
        open={!!options}
        onOpenChange={(open) => {
          if (!open) finish(false);
        }}
      >
        <AlertDialogContent
          onCloseAutoFocus={(event) => {
            // This shared dialog has no Radix Trigger; restore its actual caller.
            event.preventDefault();
            if (returnFocus.current?.isConnected) returnFocus.current.focus();
          }}
        >
          <AlertDialogHeader>
            <AlertDialogTitle>{options?.title}</AlertDialogTitle>
            <AlertDialogDescription>
              {options?.description}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel onClick={() => finish(false)}>
              Cancel
            </AlertDialogCancel>
            <AlertDialogAction
              className={
                options?.destructive
                  ? "bg-destructive text-background hover:bg-destructive/90"
                  : ""
              }
              onClick={() => finish(true)}
            >
              {options?.action ?? "Confirm"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </ConfirmContext.Provider>
  );
}
export function useConfirm() {
  return useContext(ConfirmContext);
}
export function IconButton({
  label,
  children,
  ...props
}: ComponentProps<typeof Button> & { label: string }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button variant="ghost" size="icon" aria-label={label} {...props}>
          {children}
        </Button>
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}
export function CopyButton({
  text,
  label = "Copy",
}: {
  text: string;
  label?: string;
}) {
  return (
    <IconButton
      label={label}
      onClick={() =>
        navigator.clipboard
          .writeText(text)
          .then(() => toast.success("Copied to clipboard"))
          .catch(() =>
            toast.error(
              "Clipboard permission denied. Select and copy the text manually.",
            ),
          )
      }
    >
      <Copy />
    </IconButton>
  );
}
export function RefreshButton({
  busy,
  onClick,
  label = "Refresh",
}: {
  busy?: boolean;
  onClick: () => void;
  label?: string;
}) {
  return (
    <IconButton label={label} disabled={busy} onClick={onClick}>
      {busy ? <Loader2 className="animate-spin" /> : <RotateCw />}
    </IconButton>
  );
}
export function ErrorNotice({
  message,
  retry,
}: {
  message: string;
  retry?: () => void;
}) {
  return (
    <div className="error-notice" role="alert">
      <AlertCircle className="size-4 shrink-0" />
      <span>{message}</span>
      {retry && (
        <Button size="xs" variant="outline" onClick={retry}>
          Retry
        </Button>
      )}
    </div>
  );
}
export function EncodingSelect({
  value,
  onChange,
  label,
  disabled,
  json = true,
}: {
  value: Encoding;
  onChange: (value: Encoding) => void;
  label: string;
  disabled?: boolean;
  json?: boolean;
}) {
  return (
    <Select
      value={value}
      onValueChange={(value) => onChange(value as Encoding)}
      disabled={disabled}
    >
      <SelectTrigger aria-label={label} className="w-25 font-mono text-xs">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {(
          ["text", ...(json ? ["json"] : []), "hex", "base64"] as Encoding[]
        ).map((e) => (
          <SelectItem key={e} value={e}>
            {e === "json"
              ? "JSON"
              : e === "base64"
                ? "Base64"
                : e === "hex"
                  ? "Hex"
                  : "Text"}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
export function JsonCode({ text }: { text: string }) {
  // Highlight lexical tokens without parsing/re-serializing large JSON numbers.
  const tokens = text.split(
    /("(?:\\.|[^"\\])*"\s*:|"(?:\\.|[^"\\])*"|\b(?:true|false|null)\b|-?\b\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)/g,
  );
  return (
    <code>
      {tokens.map((token, i) => (
        <span
          key={i}
          className={
            token.startsWith('"')
              ? token.trimEnd().endsWith(":")
                ? "syntax-key"
                : "syntax-string"
              : /^(true|false|null)$/.test(token)
                ? "syntax-literal"
                : /^-?\d/.test(token)
                  ? "syntax-number"
                  : undefined
          }
        >
          {token}
        </span>
      ))}
    </code>
  );
}
