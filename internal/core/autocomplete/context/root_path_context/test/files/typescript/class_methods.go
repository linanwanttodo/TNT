// 测试夹具：classMethods.ts 的源码内容（原 TS 夹具文件，供解析与定义跳转测试使用）。

// 来源：core/autocomplete/context/root-path-context/test/files/typescript/classMethods.ts
package typescript

// ClassMethods 是夹具文件 classMethods.ts 的原始内容。
const ClassMethods = `// @ts-nocheck

class Group {
  getPersonAddress(person: Person): Address {
    // TODO
  }

  getHardcodedAddress(): Address {
    // TODO
  }

  addPerson(person: Person) {
    // TODO
  }

  addPeople(people: Person[]) {
    // TODO
  }

  getAddresses(people: Person[]): Address[] {
    // TODO
  }

  logPersonWithAddress(person: Person<Address>): Person<Address> {
    // TODO
  }

  logPersonOrAddress(person: Person | Address): Person | Address {
    // TODO
  }

  logPersonAndAddress(person: Person, address: Address) {
    // TODO
  }
}
`
