<script lang="ts">
  import { t } from '../lib/i18n';

  interface Props {
    checked: boolean;
    /** The visible name of the setting; it is also the accessible name. */
    label: string;
    /** The name stands beside the switch already; it is kept for a screen reader. */
    bare?: boolean;
    disabled?: boolean;
    onchange: (checked: boolean) => void;
    testid?: string;
  }
  let { checked, label, bare = false, disabled = false, onchange, testid }: Props = $props();
</script>

<!-- A native checkbox with the role switch: name, state and keyboard come from the browser. The word beside
     the track says the state too, so it never depends on the colour. The page decides what is shown: the box
     goes back to `checked` until the new value arrives. -->
<label class="switch" class:disabled>
  <span class={bare ? 'visually-hidden' : 'name'}>{label}</span>
  <input
    type="checkbox"
    role="switch"
    {checked}
    {disabled}
    data-testid={testid}
    onchange={(e) => {
      const wanted = e.currentTarget.checked;
      e.currentTarget.checked = checked;
      onchange(wanted);
    }}
  />
  <span class="word" aria-hidden="true">{checked ? t.setOn : t.setOff}</span>
</label>

<style>
  .switch {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-height: 2rem;
    font-size: var(--text-sm);
    cursor: pointer;
  }

  .disabled {
    cursor: not-allowed;
  }

  .name {
    flex: 1;
    min-width: 0;
    color: var(--color-text-secondary);
  }

  .word {
    min-width: 1.75rem;
    text-align: end;
    font-weight: var(--weight-medium);
  }

  input {
    position: relative;
    flex: none;
    width: 2.25rem;
    height: 1.5rem;
    margin: 0;
    appearance: none;
    -webkit-appearance: none;
    background: var(--color-border-strong);
    border: 2px solid transparent;
    border-radius: var(--radius-full);
    cursor: inherit;
  }

  input::before {
    content: '';
    position: absolute;
    inset-block-start: 0.125rem;
    inset-inline-start: 0.125rem;
    width: 1rem;
    height: 1rem;
    background: var(--color-surface);
    border-radius: var(--radius-full);
  }

  input:checked {
    background: var(--color-accent);
  }

  input:checked::before {
    inset-inline-start: 0.875rem;
  }

  @media (forced-colors: active) {
    input {
      border-color: ButtonText;
    }

    input::before {
      background: ButtonText;
    }

    input:checked::before {
      background: Highlight;
    }
  }

  /* Phone: the whole row is the target, at least 44 CSS px (tokens.css). */
  @media (max-width: 39.999rem) {
    .switch {
      min-height: var(--target-touch);
    }
  }
</style>
