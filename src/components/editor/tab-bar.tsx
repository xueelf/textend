import closeIconSvg from '@tabler/icons/outline/x.svg' with { type: 'text' };

import { Icon } from '@/components/icon';
import { useEditor } from '@/hooks';

export function TabBar() {
  const { activeTabId, closeTab, switchTab, tabs } = useEditor();

  return (
    <div class="tab-bar">
      {tabs.value.map(tab => (
        <div
          key={tab.id}
          class={`tab-bar__item${tab.id === activeTabId.value ? ' tab-bar__item--active' : ''}`}
        >
          <button
            class="tab-bar__select"
            type="button"
            onClick={() => switchTab(tab.id)}
          >
            {tab.isModified && <span class="tab-bar__modified" />}
            <span class="tab-bar__title">{tab.name}</span>
          </button>
          <button
            aria-label={`Close ${tab.name}`}
            class="tab-bar__close"
            title="Close"
            type="button"
            onClick={async () => {
              await closeTab(tab.id);
            }}
          >
            <Icon svg={closeIconSvg} size={14} />
          </button>
        </div>
      ))}
    </div>
  );
}
