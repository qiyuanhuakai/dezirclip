import { useId, type ComponentProps } from "react";
import { Check } from "lucide-react";
import { Button, FieldView } from "@deziro/ui-react/controls";

export function BackupChoices<T extends string>({ label, value, options, disabled, onChange }: {
    readonly label: string;
    readonly value: T;
    readonly options: readonly { value: T; label: string }[];
    readonly disabled: boolean;
    readonly onChange: (value: T) => void;
}) {
    const group = useId();
    return <fieldset className="data-form-group data-choice-group" disabled={disabled}>
        <legend className="data-label">{label}</legend>
        <div className="data-radio-group">
            {options.map(option => <label className="data-radio-item" key={option.value}>
                <input type="radio" name={group} checked={value === option.value} onChange={() => onChange(option.value)} />
                <span>{option.label}</span>
            </label>)}
        </div>
    </fieldset>;
}

export function BackupField({ browse, onBrowse, disabled, ...input }: ComponentProps<"input"> & {
    readonly label: string;
    readonly error?: string;
    readonly browse?: string;
    readonly onBrowse?: () => void;
}) {
    return <FieldView {...input} disabled={disabled}
        classes={{ root: "data-form-group", label: "data-label", input: browse ? "data-input data-input-path" : "data-input",
            error: "data-error", actionRow: "data-path-row" }}
        action={browse && <Button className="btn-icon btn-icon-export-browse" disabled={disabled} onClick={onBrowse}>{browse}</Button>} />;
}

export function BackupPreview({ label, entries }: { readonly label: string; readonly entries: readonly string[] }) {
    const title = useId();
    return <div className="data-form-group">
        <div className="data-label" id={title}>{label}</div>
        <ul className="data-preview-list" aria-labelledby={title}>
            {entries.map((entry, index) => <li className="data-preview-item" key={index} title={entry}>{entry}</li>)}
        </ul>
    </div>;
}

export function BackupReplaceConfirmation({ label, checked, disabled, onChange }: {
    readonly label: string;
    readonly checked: boolean;
    readonly disabled: boolean;
    readonly onChange: (checked: boolean) => void;
}) {
    return <label className="data-replace-confirm">
        <input type="checkbox" checked={checked} disabled={disabled} onChange={event => onChange(event.target.checked)} />
        <span className="data-replace-mark" aria-hidden="true">{checked && <Check size={12} />}</span>
        <span>{label}</span>
    </label>;
}
