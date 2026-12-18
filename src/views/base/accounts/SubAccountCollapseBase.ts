// fork: sub-accounts of an account are collapsed in the mobile account list unless expanded;
// expanded accounts are remembered per device
import { ref } from 'vue';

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
