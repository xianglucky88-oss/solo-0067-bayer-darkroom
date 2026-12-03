import { element, labeled } from './dom.js';
import { fields } from './fields.js';
export function mount(form, update) {
  const controls = fields.map(({
    key,
    label,
    options,
    checkbox,
    min,
    max,
    step
  }) => {
    const control = element(checkbox ? 'input' : options ? 'select' : 'input');
    if (checkbox) {
      control.type = 'checkbox';
    } else if (options) {
      for (const [value, name] of options) {
        const option = element('option', name);
        option.value = value;
        control.append(option);
      }
    } else {
      Object.assign(control, {
        type: 'number',
        min,
        max,
        step: step ?? 1,
        required: true
      });
    }
    control.addEventListener('change', () => {
      if (checkbox || control.checkValidity()) update(key, checkbox ? control.checked : control.valueAsNumber);
    });
    form.append(labeled(label, control));
    return [key, control];
  });
  return input => {
    for (const [key, control] of controls) {
      if (control.type === 'checkbox') control.checked = Boolean(input[key]);
      else control.value = input[key] ?? '';
    }
  };
}
