// fork: sub-accounts of an account are collapsed in the mobile account list unless expanded;
// expanded accounts are remembered per device
import { ref, onMounted, onBeforeUnmount } from 'vue';

const expandedAccountsLocalStorageKey = 'ebk_app_expanded_accounts';

function loadExpanded(): Record<string, boolean> {
    try {
        const ids = JSON.parse(localStorage.getItem(expandedAccountsLocalStorageKey) || '[]') as string[];
        const result: Record<string, boolean> = {};

        for (const id of Array.isArray(ids) ? ids : []) {
            result[String(id)] = true;
        }

        return result;
    } catch {
        return {};
    }
}

export function useSubAccountCollapseBase() {
    const expandedAccounts = ref<Record<string, boolean>>(loadExpanded());

    function isExpanded(accountId: string): boolean {
        return !!expandedAccounts.value[accountId];
    }

    function toggleExpanded(accountId: string): void {
        const expanded = { ...expandedAccounts.value };

        if (expanded[accountId]) {
            delete expanded[accountId];
        } else {
            expanded[accountId] = true;
        }

        expandedAccounts.value = expanded;

        try {
            localStorage.setItem(expandedAccountsLocalStorageKey, JSON.stringify(Object.keys(expanded)));
        } catch {
            // storage disabled: the state lasts for this session
        }
    }

    return {
        isExpanded,
        toggleExpanded
    };
}

// the toggle sits inside the link of the account row. Framework7 navigates on a click captured at
// document (modules/touch: document.addEventListener('click', ..., true)), before any handler of the
// toggle runs, but it skips navigation when the event has preventF7Router set. A capture listener on
// window runs before the one on document, so it can set the flag in time.
export const SUB_ACCOUNT_TOGGLE_SELECTOR = '.sub-account-toggle';

interface ClosestCapable {
    closest(selector: string): unknown;
}

interface F7RoutableEvent {
    target: unknown;
    preventF7Router?: boolean;
}

export function markSubAccountToggleClick(e: F7RoutableEvent): boolean {
    const target = e.target as Partial<ClosestCapable> | null;

    if (!target || typeof target.closest !== 'function' || !target.closest(SUB_ACCOUNT_TOGGLE_SELECTOR)) {
        return false;
    }

    e.preventF7Router = true;
    return true;
}

export function useSubAccountToggleClickGuard(): void {
    const listener = (e: Event): void => {
        markSubAccountToggleClick(e as unknown as F7RoutableEvent);
    };

    onMounted(() => {
        window.addEventListener('click', listener, true);
    });

    onBeforeUnmount(() => {
        window.removeEventListener('click', listener, true);
    });
}
